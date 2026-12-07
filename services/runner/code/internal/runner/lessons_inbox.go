package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitpublish"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github"
)

// The Learning inbox (EXTENSIONS.md, "Lessons"): every lesson a review
// proposed (a lessons.v1 report, artifacts/lessons.go) in every workspace,
// deleted ones whose artifacts were kept included, with the person's decision
// on each. The reports stay as the reviews wrote them; the decisions are the
// person's and live apart, in lessons-inbox.json in the state folder:
//
//   - Accept on a repository lesson applies it as a pull request (ApplyLessons):
//     a fresh workspace on a lessons/<date> branch from the repository's
//     default branch, never the person's checkout, with the edit committed,
//     pushed and opened as a tracked pull request citing the evidence.
//   - Accept on a personal lesson files it in the person's profile through
//     AddPersonalLesson (lessons_know_me.go), the seam Know Me re-points.
//   - Reject remembers the lesson by its fingerprint: the same lesson,
//     proposed again by any review, is not pending again, and reviews are
//     told what the person rejected.
//   - Edit changes the exact edit before accepting.

// Statuses of a proposed lesson.
const (
	LessonPending  = "pending"
	LessonAccepted = "accepted"
	LessonRejected = "rejected"
	LessonApplied  = "applied"
)

var (
	// ErrInvalidLesson is a decision the inbox will never take as asked.
	ErrInvalidLesson = errors.New("invalid lesson decision")
	// ErrGitHubNotConnected refuses Apply as PR without a GitHub connection;
	// the person can copy the edit instead.
	ErrGitHubNotConnected = errors.New("GitHub isn't connected: connect it in Settings → Repositories to apply lessons as a pull request, or copy the edit")
)

// LessonDecision is the person's decision on one proposal, by key.
type LessonDecision struct {
	Status string `json:"status"`
	// Find and Text replace the proposal's edit once the person edited it.
	Find *string `json:"find,omitempty"`
	Text *string `json:"text,omitempty"`
	// Where an applied lesson went: a pull request, or the person's profile.
	AppliedTo   string `json:"appliedTo,omitempty"`
	PullRequest string `json:"pullRequest,omitempty"`
	Number      int64  `json:"number,omitempty"`
	Repository  string `json:"repository,omitempty"`
	// The workspace and branch Apply made the commit in.
	Workspace string `json:"workspace,omitempty"`
	Branch    string `json:"branch,omitempty"`
	// Proposed is the digest of the proposal as the review wrote it when the
	// person decided: a review that republishes the same id with other
	// content proposes a new lesson, and the decision no longer holds.
	Proposed string `json:"proposed,omitempty"`
	At       int64  `json:"at"`
}

// RejectedLesson is a lesson the person said no to, remembered by fingerprint.
type RejectedLesson struct {
	Title string `json:"title"`
	Scope string `json:"scope"`
	// Path is the file within its repository (no workspace folder), or the
	// profile section of a personal lesson.
	Path string `json:"path"`
	Text string `json:"text"`
	Key  string `json:"key"`
	At   int64  `json:"at"`
}

type lessonDecisions struct {
	Decisions map[string]LessonDecision `json:"decisions"`
	Rejected  map[string]RejectedLesson `json:"rejected"`
}

// LessonItem is one proposal in the inbox.
type LessonItem struct {
	// Key names it: "<workspace>/<report>/<proposal id>".
	Key                                   string
	Workspace, WorkspaceName, ReviewTitle string
	WorkspaceDeleted                      bool
	Artifact                              string
	ReviewedAt                            int64
	// Proposal is the lesson as it stands: the person's edit applied.
	Proposal artifacts.LessonProposal
	Edited   bool
	Status   string
	// PreviouslyRejected: the person rejected the same lesson in another review.
	PreviouslyRejected bool
	Decision           LessonDecision
	// proposed is the digest of the proposal as the review wrote it.
	proposed string
}

// proposalDigest names a proposal's exact content, as its review wrote it.
func proposalDigest(p artifacts.LessonProposal) string {
	data, _ := json.Marshal(p)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// decisionOf is the decision on item to change: the recorded one when it was
// made on this very proposal, a fresh one when the review has since proposed
// something else under the same id.
func decisionOf(state *lessonDecisions, item LessonItem) LessonDecision {
	d := state.Decisions[item.Key]
	if d.Proposed != "" && d.Proposed != item.proposed {
		d = LessonDecision{}
	}
	d.Proposed = item.proposed
	return d
}

// LessonReviewResult is a review in the inbox that has no proposal to decide:
// no-lessons ("Reviewed: no new lessons"), in-progress, failed, or a legacy
// prose report.
type LessonReviewResult struct {
	Workspace, WorkspaceName, Artifact, Title string
	WorkspaceDeleted                          bool
	Outcome, Summary                          string
	At                                        int64
}

// Results of a review without a proposal, besides the lessons.v1 outcomes.
const (
	LessonReviewFailed = "failed"
	LessonReviewLegacy = "legacy"
)

// LessonInbox is the Learning inbox: proposals newest first, and the reviews
// that proposed nothing.
type LessonInbox struct {
	Items           []LessonItem
	Reviews         []LessonReviewResult
	Pending         int
	GitHubConnected bool
}

var lessonReport = regexp.MustCompile(`^archive-[0-9a-f]{64}$`)

func (b *Bench) lessonInboxPath() string {
	return filepath.Join(b.Config.State, "lessons-inbox.json")
}

// lessonDecisionsLocked reads the decisions once. Hold lessonInboxMu.
func (b *Bench) lessonDecisionsLocked() (*lessonDecisions, error) {
	if b.lessonInbox != nil {
		return b.lessonInbox, nil
	}
	state := &lessonDecisions{}
	raw, err := os.ReadFile(b.lessonInboxPath())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if err = json.Unmarshal(raw, state); err != nil {
			return nil, fmt.Errorf("lessons inbox is unreadable: %w", err)
		}
	}
	if state.Decisions == nil {
		state.Decisions = map[string]LessonDecision{}
	}
	if state.Rejected == nil {
		state.Rejected = map[string]RejectedLesson{}
	}
	b.lessonInbox = state
	return state, nil
}

// changeLessonDecisions changes the decisions and writes them before anyone
// reads the change.
func (b *Bench) changeLessonDecisions(change func(*lessonDecisions) error) error {
	b.lessonInboxMu.Lock()
	defer b.lessonInboxMu.Unlock()
	current, err := b.lessonDecisionsLocked()
	if err != nil {
		return err
	}
	next := &lessonDecisions{Decisions: maps.Clone(current.Decisions), Rejected: maps.Clone(current.Rejected)}
	if err = change(next); err != nil {
		return err
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err = writeFileAtomic(b.lessonInboxPath(), data); err != nil {
		return err
	}
	b.lessonInbox = next
	return nil
}

func (b *Bench) lessonDecisionsSnapshot() (lessonDecisions, error) {
	b.lessonInboxMu.Lock()
	defer b.lessonInboxMu.Unlock()
	state, err := b.lessonDecisionsLocked()
	if err != nil {
		return lessonDecisions{}, err
	}
	return lessonDecisions{Decisions: maps.Clone(state.Decisions), Rejected: maps.Clone(state.Rejected)}, nil
}

// lessonFingerprint names a lesson apart from the review that proposed it:
// its scope, its file within the repository (or profile section), and its
// text, compared without case or spacing.
func lessonFingerprint(p artifacts.LessonProposal) (string, RejectedLesson) {
	where := p.Section
	if p.Target != nil {
		_, where, _ = strings.Cut(p.Target.Path, "/")
	}
	text := strings.Join(strings.Fields(strings.ToLower(p.Edit.Text)), " ")
	sum := sha256.Sum256([]byte(p.Scope + "\x00" + strings.ToLower(where) + "\x00" + text))
	return hex.EncodeToString(sum[:]), RejectedLesson{Title: p.Title, Scope: p.Scope, Path: where, Text: p.Edit.Text}
}

func edited(p artifacts.LessonProposal, d LessonDecision) (artifacts.LessonProposal, bool) {
	changed := false
	if d.Text != nil && *d.Text != p.Edit.Text {
		p.Edit.Text, changed = *d.Text, true
	}
	if d.Find != nil && *d.Find != p.Edit.Find {
		p.Edit.Find, changed = *d.Find, true
	}
	return p, changed
}

func (b *Bench) lessonsOn() error {
	if !b.workflowEnabled(power.GrantCompound) {
		return errors.New("turn on Lessons first: Settings → Extensions")
	}
	if b.Collections == nil || b.Artifacts == nil {
		return errors.New("lessons need workspaces")
	}
	return nil
}

func (b *Bench) githubPullsConnected() bool {
	return b.GitHub != nil && b.GitHubPulls != nil && b.GitHub.Status().State == "connected"
}

// ListLessons is the Learning inbox across every workspace, deleted ones
// whose artifacts were kept included.
func (b *Bench) ListLessons(ctx context.Context) (LessonInbox, error) {
	if err := b.lessonsOn(); err != nil {
		return LessonInbox{}, err
	}
	state, err := b.lessonDecisionsSnapshot()
	if err != nil {
		return LessonInbox{}, err
	}
	inbox := LessonInbox{GitHubConnected: b.githubPullsConnected()}
	for _, ws := range b.Collections.ListForArtifacts() {
		if ctx.Err() != nil {
			return LessonInbox{}, ctx.Err()
		}
		reports, err := b.Artifacts.List(ws.ID)
		if err != nil {
			continue
		}
		deleted := ws.State == "deleted"
		for _, report := range reports {
			if report.Kind != "report" || !lessonReport.MatchString(report.ID) || (report.Retired != nil && !deleted) {
				continue
			}
			latest := report.Versions[len(report.Versions)-1]
			result := LessonReviewResult{Workspace: ws.ID, WorkspaceName: ws.Name, WorkspaceDeleted: deleted, Artifact: report.ID, Title: report.Title, At: report.UpdatedAt}
			if report.Format != "json" || latest.Schema != artifacts.LessonsSchema {
				result.Outcome = map[string]string{"failure": LessonReviewFailed, "started": artifacts.LessonsInProgress}[latest.Source.TurnID]
				if result.Outcome == "" {
					result.Outcome = LessonReviewLegacy
				}
				inbox.Reviews = append(inbox.Reviews, result)
				continue
			}
			doc, err := b.Artifacts.Get(ws.ID, report.ID, 0)
			if err != nil {
				continue
			}
			lessons, err := artifacts.ParseLessons(doc.Content)
			if err != nil {
				continue
			}
			if lessons.Outcome != artifacts.LessonsProposed {
				result.Outcome, result.Summary = lessons.Outcome, lessons.Summary
				inbox.Reviews = append(inbox.Reviews, result)
				continue
			}
			for _, p := range lessons.Proposals {
				key := ws.ID + "/" + report.ID + "/" + p.ID
				proposed := proposalDigest(p)
				decision, decided := state.Decisions[key]
				if decided && decision.Proposed != "" && decision.Proposed != proposed {
					decision, decided = LessonDecision{}, false
				}
				item := LessonItem{Key: key, Workspace: ws.ID, WorkspaceName: ws.Name, WorkspaceDeleted: deleted, Artifact: report.ID, ReviewTitle: report.Title, ReviewedAt: report.UpdatedAt, Status: LessonPending, Decision: decision, proposed: proposed}
				item.Proposal, item.Edited = edited(p, decision)
				if decided {
					item.Status = decision.Status
				} else if _, rejected := state.Rejected[fingerprintOf(item.Proposal)]; rejected {
					item.Status, item.PreviouslyRejected = LessonRejected, true
				}
				if item.Status == LessonPending {
					inbox.Pending++
				}
				inbox.Items = append(inbox.Items, item)
			}
		}
	}
	sort.SliceStable(inbox.Items, func(i, j int) bool { return inbox.Items[i].ReviewedAt > inbox.Items[j].ReviewedAt })
	sort.SliceStable(inbox.Reviews, func(i, j int) bool { return inbox.Reviews[i].At > inbox.Reviews[j].At })
	return inbox, nil
}

func fingerprintOf(p artifacts.LessonProposal) string {
	fingerprint, _ := lessonFingerprint(p)
	return fingerprint
}

// lessonItem is the inbox's item of key.
func (b *Bench) lessonItem(ctx context.Context, key string) (LessonItem, error) {
	inbox, err := b.ListLessons(ctx)
	if err != nil {
		return LessonItem{}, err
	}
	for _, item := range inbox.Items {
		if item.Key == key {
			return item, nil
		}
	}
	return LessonItem{}, fmt.Errorf("%w: no proposed lesson %q", ErrInvalidLesson, key)
}

// Decisions DecideLesson takes.
const (
	DecideAccept = "accept"
	DecideReject = "reject"
	DecideEdit   = "edit"
)

// DecideLesson records the person's decision on one proposal: accept (the
// lesson is agreed and waits for Apply or Copy edit), reject (remembered by
// fingerprint, so no review proposes it again), or edit (the exact edit
// replaced by find and text; the lesson stays where it was).
func (b *Bench) DecideLesson(ctx context.Context, key, decision, find, text string) (LessonItem, error) {
	item, err := b.lessonItem(ctx, key)
	if err != nil {
		return LessonItem{}, err
	}
	if item.Status == LessonApplied {
		return LessonItem{}, fmt.Errorf("%w: this lesson was already applied", ErrInvalidLesson)
	}
	now := time.Now().UnixMilli()
	err = b.changeLessonDecisions(func(state *lessonDecisions) error {
		d := decisionOf(state, item)
		d.At = now
		switch decision {
		case DecideAccept:
			d.Status = LessonAccepted
		case DecideReject:
			d.Status = LessonRejected
			fingerprint, rejected := lessonFingerprint(item.Proposal)
			rejected.Key, rejected.At = key, now
			state.Rejected[fingerprint] = rejected
		case DecideEdit:
			next := item.Proposal
			next.Edit = artifacts.LessonEdit{Find: find, Text: text}
			check := artifacts.Lessons{Schema: artifacts.LessonsSchema, Outcome: artifacts.LessonsProposed, Proposals: []artifacts.LessonProposal{next}}
			if err := check.Validate(); err != nil {
				return fmt.Errorf("%w: %v", ErrInvalidLesson, err)
			}
			d.Find, d.Text = &find, &text
			if d.Status == "" || d.Status == LessonRejected {
				d.Status = LessonPending
			}
		default:
			return fmt.Errorf("%w: decide accept, reject or edit, not %q", ErrInvalidLesson, decision)
		}
		if decision != DecideReject && item.PreviouslyRejected {
			// Deciding again on a lesson rejected elsewhere: the person changed their mind.
			delete(state.Rejected, fingerprintOf(item.Proposal))
		}
		state.Decisions[key] = d
		return nil
	})
	if err != nil {
		return LessonItem{}, err
	}
	return b.lessonItem(ctx, key)
}

// rejectedLessonsNote is what a review is told about the lessons the person
// rejected, so it does not propose them again: the newest 20.
func (b *Bench) rejectedLessonsNote() string {
	state, err := b.lessonDecisionsSnapshot()
	if err != nil || len(state.Rejected) == 0 {
		return ""
	}
	rejected := slices.Collect(maps.Values(state.Rejected))
	sort.Slice(rejected, func(i, j int) bool { return rejected[i].At > rejected[j].At })
	var note strings.Builder
	note.WriteString("\nLessons the person rejected. Never propose these, or the same lesson reworded, again:\n")
	for _, r := range rejected[:min(20, len(rejected))] {
		text := r.Text
		if len(text) > 300 {
			text = strings.ToValidUTF8(text[:300], "") + "…"
		}
		fmt.Fprintf(&note, "- %s (%s %s): %s\n", r.Title, r.Scope, r.Path, strings.Join(strings.Fields(text), " "))
	}
	return note.String()
}

// LessonApplication is what Apply as PR did.
type LessonApplication struct {
	Workspace, Member, Branch, Repository, PullRequest string
	Number                                             int64
	Commit                                             string
	Items                                              []LessonItem
}

// ApplyLessons applies repository lessons of one repository as one pull
// request. The commit is never made in the person's checkout or in a
// worktree with their changes: it is made in a fresh workspace, on a new
// lessons/<date> branch from the repository's default branch (refreshed from
// origin first), which Lazybox then tracks like any workspace, and its pull
// request like any it opened. A retry after a failure resumes the same
// workspace and branch.
func (b *Bench) ApplyLessons(ctx context.Context, keys []string) (LessonApplication, error) {
	if len(keys) == 0 || len(keys) > 20 {
		return LessonApplication{}, fmt.Errorf("%w: apply 1 to 20 lessons at a time", ErrInvalidLesson)
	}
	b.lessonApplyMu.Lock()
	defer b.lessonApplyMu.Unlock()
	inbox, err := b.ListLessons(ctx)
	if err != nil {
		return LessonApplication{}, err
	}
	var items []LessonItem
	for _, key := range keys {
		i := slices.IndexFunc(inbox.Items, func(item LessonItem) bool { return item.Key == key })
		if i < 0 {
			return LessonApplication{}, fmt.Errorf("%w: no proposed lesson %q", ErrInvalidLesson, key)
		}
		item := inbox.Items[i]
		switch {
		case slices.ContainsFunc(items, func(seen LessonItem) bool { return seen.Key == key }):
			return LessonApplication{}, fmt.Errorf("%w: %q is listed twice", ErrInvalidLesson, item.Proposal.Title)
		case item.Proposal.Scope != artifacts.ScopeRepository:
			return LessonApplication{}, fmt.Errorf("%w: “%s” is about you: add it to your profile instead", ErrInvalidLesson, item.Proposal.Title)
		case item.Status == LessonApplied || item.Status == LessonRejected:
			return LessonApplication{}, fmt.Errorf("%w: “%s” is %s", ErrInvalidLesson, item.Proposal.Title, item.Status)
		}
		items = append(items, item)
	}
	// Every lesson's repository: the member of its reviewed workspace that its
	// path starts with. The record outlives a deleted workspace.
	repositoryID := ""
	for _, item := range items {
		id, err := b.lessonRepository(item)
		if err != nil {
			return LessonApplication{}, err
		}
		if repositoryID != "" && id != repositoryID {
			return LessonApplication{}, fmt.Errorf("%w: one pull request applies lessons of one repository; apply the others apart", ErrInvalidLesson)
		}
		repositoryID = id
	}
	repo, ok := b.Collections.Repository(repositoryID)
	if !ok || repo.Unavailable != "" {
		return LessonApplication{}, fmt.Errorf("the repository of these lessons is no longer on this Runner")
	}
	if !b.githubPullsConnected() {
		return LessonApplication{}, ErrGitHubNotConnected
	}
	git := gitpublish.Git{}
	origin, err := git.Origin(ctx, repo.Path)
	if err != nil {
		return LessonApplication{}, err
	}
	if origin.GitHub == "" {
		return LessonApplication{}, errors.New("this repository's origin is not on GitHub: a pull request needs GitHub; copy the edit instead")
	}
	// Accepted from here: a failure leaves them accepted, and a retry resumes.
	now := time.Now().UnixMilli()
	if err = b.changeLessonDecisions(func(state *lessonDecisions) error {
		for _, item := range items {
			d := decisionOf(state, item)
			d.Status, d.At = LessonAccepted, now
			state.Decisions[item.Key] = d
		}
		return nil
	}); err != nil {
		return LessonApplication{}, err
	}
	ws, member, err := b.lessonWorkspace(ctx, items, repositoryID, repo.Path)
	if err != nil {
		return LessonApplication{}, err
	}
	out := LessonApplication{Workspace: ws.ID, Member: member.Name, Branch: member.Branch, Repository: origin.GitHub}
	if err = b.changeLessonDecisions(func(state *lessonDecisions) error {
		for _, item := range items {
			d := decisionOf(state, item)
			d.Workspace, d.Branch = ws.ID, member.Branch
			state.Decisions[item.Key] = d
		}
		return nil
	}); err != nil {
		return out, err
	}
	folder, err := filepath.Rel(ws.Root, member.Path)
	if err != nil {
		return out, err
	}
	var paths []string
	for _, item := range items {
		_, inRepository, _ := strings.Cut(item.Proposal.Target.Path, "/")
		if err = b.writeLesson(ctx, ws.ID, folder+"/"+inRepository, item.Proposal, member.Branch); err != nil {
			return out, fmt.Errorf("“%s”: %w", item.Proposal.Title, err)
		}
		if local := filepath.FromSlash(inRepository); !slices.Contains(paths, local) {
			paths = append(paths, local)
		}
	}
	committed, err := git.Commit(ctx, member.Path, lessonCommitMessage(items), paths)
	switch {
	case err == nil:
		out.Commit = committed.Commit
		b.RecordCommit(ws.ID, member.Name, committed.Commit, committed.Subject)
	case errors.Is(err, gitpublish.ErrNothingToCommit):
		// A retry: the edit was committed before.
		if out.Commit, err = git.Head(ctx, member.Path); err != nil {
			return out, err
		}
		if out.Commit == member.BaseCommit {
			return out, errors.New("these lessons change nothing on the default branch: it already says this")
		}
	default:
		return out, err
	}
	var status github.PullRequestStatus
	readAt := b.ItemReadStart()
	err = b.GitHub.WithCredential(ctx, func(token string) error {
		if _, err := git.Push(ctx, member.Path, token); err != nil {
			return err
		}
		existing, err := b.GitHubPulls.PullRequestStatus(ctx, token, origin.GitHub, member.Branch)
		if err != nil {
			return err
		}
		if existing.Found {
			status = existing
			return nil
		}
		status, err = b.GitHubPulls.CreatePullRequest(ctx, token, origin.GitHub, github.NewPullRequest{Head: member.Branch, Title: lessonPullTitle(items), Body: lessonPullBody(items)})
		return err
	})
	if err != nil {
		return out, err
	}
	// The workspace delivers it: listed with the person's tracked items.
	b.ObservePullRequestLoop(ws.ID, member.Name, origin.GitHub, status, true, readAt)
	out.PullRequest, out.Number = status.URL, status.Number
	at := time.Now().UnixMilli()
	if err = b.changeLessonDecisions(func(state *lessonDecisions) error {
		for _, item := range items {
			d := decisionOf(state, item)
			d.Status, d.At, d.AppliedTo = LessonApplied, at, "pull-request"
			d.PullRequest, d.Number, d.Repository = status.URL, status.Number, origin.GitHub
			state.Decisions[item.Key] = d
		}
		return nil
	}); err != nil {
		return out, err
	}
	for _, item := range items {
		applied, err := b.lessonItem(ctx, item.Key)
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, applied)
	}
	return out, nil
}

// lessonRepository is the repository a repository lesson edits: the member
// of its reviewed workspace whose folder its target path starts with.
func (b *Bench) lessonRepository(item LessonItem) (string, error) {
	ws, err := b.Collections.Get(item.Workspace)
	if err != nil {
		return "", fmt.Errorf("the workspace “%s” of “%s” is gone: %w", item.WorkspaceName, item.Proposal.Title, err)
	}
	folder, _, _ := strings.Cut(item.Proposal.Target.Path, "/")
	for _, member := range ws.Members {
		if rel, err := filepath.Rel(ws.Root, member.Path); member.Name == folder || (err == nil && filepath.ToSlash(rel) == folder) {
			return member.RepositoryID, nil
		}
	}
	return "", fmt.Errorf("“%s” targets %s, which is not a repository of “%s”; edit its path", item.Proposal.Title, item.Proposal.Target.Path, item.WorkspaceName)
}

// lessonWorkspace is the workspace Apply commits in: the one an earlier
// attempt for these lessons made, or a new one on a fresh lessons/<date>
// branch from the repository's default branch.
func (b *Bench) lessonWorkspace(ctx context.Context, items []LessonItem, repositoryID, repositoryPath string) (collections.Collection, collections.Member, error) {
	if previous := items[0].Decision.Workspace; previous != "" {
		if ws, err := b.Collections.Get(previous); err == nil && ws.State == "ready" && len(ws.Members) == 1 && ws.Members[0].RepositoryID == repositoryID {
			return ws, ws.Members[0], nil
		}
	}
	keys := make([]string, 0, len(items))
	for _, item := range items {
		keys = append(keys, item.Key)
	}
	slices.Sort(keys)
	sum := sha256.Sum256([]byte(strings.Join(keys, "\x00")))
	date := time.Now().Format("2006-01-02")
	// Origin's default branch as it is now; offline, as last fetched.
	_ = b.refreshBase(ctx, "", repositoryID, repositoryID, func(string, string) error { return nil })
	// A branch origin already has (pushed from another computer, or by a
	// lessons workspace since deleted) would refuse the push on every retry.
	var onOrigin []gitpublish.RemoteBranch
	if err := b.GitHub.WithCredential(ctx, func(token string) error {
		var err error
		onOrigin, _, err = gitpublish.Git{}.RemoteBranches(ctx, repositoryPath, token)
		return err
	}); err != nil {
		return collections.Collection{}, collections.Member{}, err
	}
	for attempt := 1; attempt <= 20; attempt++ {
		branch := "lessons/" + date
		if attempt > 1 {
			branch = fmt.Sprintf("%s-%d", branch, attempt)
		}
		free, err := b.Collections.BranchFree(ctx, repositoryID, branch)
		if err != nil {
			return collections.Collection{}, collections.Member{}, err
		}
		if !free || slices.ContainsFunc(onOrigin, func(r gitpublish.RemoteBranch) bool { return r.Name == branch }) {
			continue
		}
		key := fmt.Sprintf("lessons/%x/%s", sum[:12], branch)
		ws, err := b.Collections.Create(ctx, key, collections.Spec{Name: "Lessons · " + date, Members: []collections.MemberSpec{{RepositoryID: repositoryID, BaseRef: "HEAD", Branch: branch}}})
		if errors.Is(err, collections.ErrBranchExists) {
			continue
		}
		if err != nil {
			return collections.Collection{}, collections.Member{}, err
		}
		if len(ws.Members) != 1 || !ws.Members[0].Ready {
			return collections.Collection{}, collections.Member{}, errors.New("the lessons workspace is not ready")
		}
		return ws, ws.Members[0], nil
	}
	return collections.Collection{}, collections.Member{}, errors.New("no free lessons branch for today; delete old lessons branches")
}

// writeLesson makes one lesson's edit in the lessons workspace, through the
// workspace's confined file access. Already made (a retry) is fine.
func (b *Bench) writeLesson(ctx context.Context, workspace, reference string, p artifacts.LessonProposal, branch string) error {
	file, err := b.Collections.ReadFile(ctx, workspace, reference)
	if errors.Is(err, fs.ErrNotExist) {
		if !p.Target.New {
			return fmt.Errorf("%s does not exist on %s, which starts from the default branch; edit the path, or make it a new file", p.Target.Path, branch)
		}
		_, err = b.Collections.CreateFile(ctx, workspace, reference, strings.TrimRight(p.Edit.Text, "\n")+"\n")
		return err
	}
	if err != nil {
		return err
	}
	if file.Directory || file.Binary || file.Truncated {
		return fmt.Errorf("%s is not a text file Lazybox can edit", p.Target.Path)
	}
	next, err := applyLessonEdit(file.Text, p.Edit)
	if err != nil || next == file.Text {
		return err
	}
	_, err = b.Collections.SaveFile(ctx, workspace, reference, next, file.Version)
	return err
}

// applyLessonEdit is text with the exact edit made: Find, which must appear
// once, replaced by Text; or Text added at the end. An edit already made
// leaves text as it is.
func applyLessonEdit(text string, edit artifacts.LessonEdit) (string, error) {
	if edit.Find != "" {
		switch strings.Count(text, edit.Find) {
		case 1:
			return strings.Replace(text, edit.Find, edit.Text, 1), nil
		case 0:
			if strings.Contains(text, edit.Text) {
				return text, nil
			}
			return "", errors.New("the text it replaces is no longer in the file; edit the lesson")
		default:
			return "", errors.New("the text it replaces appears more than once; edit the lesson so it names one place")
		}
	}
	addition := strings.TrimRight(edit.Text, "\n")
	if strings.Contains(text, addition) {
		return text, nil
	}
	switch {
	case text == "" || strings.HasSuffix(text, "\n\n"):
	case strings.HasSuffix(text, "\n"):
		text += "\n"
	default:
		text += "\n\n"
	}
	return text + addition + "\n", nil
}

func lessonCommitMessage(items []LessonItem) string {
	var message strings.Builder
	if len(items) == 1 {
		fmt.Fprintf(&message, "docs(agents): %s\n\n", lessonLowerFirst(items[0].Proposal.Title))
	} else {
		fmt.Fprintf(&message, "docs(agents): apply %d lessons from reviewed work\n\n", len(items))
	}
	for _, item := range items {
		fmt.Fprintf(&message, "- %s (%s)\n", item.Proposal.Title, item.Proposal.Target.Path)
	}
	message.WriteString("\nProposed by a Lazybox lesson review and accepted in the Learning inbox.\n")
	return message.String()
}

func lessonLowerFirst(s string) string {
	if s == "" || strings.ToUpper(s[:1]) != s[:1] || (len(s) > 1 && strings.ToUpper(s[1:2]) == s[1:2]) {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

func lessonPullTitle(items []LessonItem) string {
	if len(items) == 1 {
		return "docs(agents): " + lessonLowerFirst(items[0].Proposal.Title)
	}
	return fmt.Sprintf("docs(agents): apply %d lessons from reviewed work", len(items))
}

// lessonPullBody cites each lesson's evidence: its quotes, and the review,
// workspace and conversation turn they come from.
func lessonPullBody(items []LessonItem) string {
	var body strings.Builder
	body.WriteString("Lessons from reviewed work, proposed by a Lazybox lesson review (Lessons · Compound Engineering) and accepted in the Learning inbox.\n")
	for _, item := range items {
		p := item.Proposal
		_, inRepository, _ := strings.Cut(p.Target.Path, "/")
		fmt.Fprintf(&body, "\n### %s\n\n`%s`", p.Title, inRepository)
		if p.Target.New {
			body.WriteString(" (new file)")
		}
		body.WriteString("\n")
		if p.Rationale != "" {
			fmt.Fprintf(&body, "\n%s\n", publicLines(p.Rationale))
		}
		body.WriteString("\n**Evidence**\n")
		for _, e := range p.Evidence {
			for _, line := range strings.Split(publicLines(strings.TrimSpace(e.Quote)), "\n") {
				fmt.Fprintf(&body, "\n> %s", line)
			}
			fmt.Fprintf(&body, "\n\n— %s, conversation `%s`", item.ReviewTitle, e.Conversation)
			if e.Turn > 0 {
				fmt.Fprintf(&body, ", turn %d", e.Turn)
			}
			fmt.Fprintf(&body, " (workspace “%s”)\n", item.WorkspaceName)
		}
	}
	return body.String()
}

// withheldLine stands for a line of a conversation a pull request leaves out.
const withheldLine = "[line withheld: it may hold a secret]"

// publicLines is text from a conversation as a pull request may show it: a
// line that may hold a secret (secretLike, as the Remember chips use) is
// withheld, since the repository may be public.
func publicLines(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if secretLike.MatchString(line) {
			lines[i] = withheldLine
		}
	}
	return strings.Join(lines, "\n")
}

// AddLessonToKnowMe files a personal lesson in the person's profile through
// AddPersonalLesson (lessons_know_me.go) and marks it applied.
func (b *Bench) AddLessonToKnowMe(ctx context.Context, key string) (LessonItem, error) {
	item, err := b.lessonItem(ctx, key)
	if err != nil {
		return LessonItem{}, err
	}
	if item.Proposal.Scope != artifacts.ScopePersonal {
		return LessonItem{}, fmt.Errorf("%w: “%s” is about the repository: apply it as a pull request", ErrInvalidLesson, item.Proposal.Title)
	}
	if item.Status == LessonApplied || item.Status == LessonRejected {
		return LessonItem{}, fmt.Errorf("%w: “%s” is %s", ErrInvalidLesson, item.Proposal.Title, item.Status)
	}
	if err = b.AddPersonalLesson(ctx, PersonalLesson{Section: item.Proposal.Section, Text: item.Proposal.Edit.Text, Title: item.Proposal.Title, Evidence: item.Proposal.Evidence, Source: key}); err != nil {
		return LessonItem{}, err
	}
	if err = b.changeLessonDecisions(func(state *lessonDecisions) error {
		d := decisionOf(state, item)
		d.Status, d.At, d.AppliedTo = LessonApplied, time.Now().UnixMilli(), "know-me"
		state.Decisions[key] = d
		return nil
	}); err != nil {
		return LessonItem{}, err
	}
	return b.lessonItem(ctx, key)
}

// lessonTitle is "Lessons · <work>", the title of a review's report.
func lessonTitle(subject string) string {
	title := "Lessons · " + strings.Join(strings.Fields(subject), " ")
	if len(title) > 190 {
		title = strings.ToValidUTF8(title[:189], "") + "…"
	}
	return title
}
