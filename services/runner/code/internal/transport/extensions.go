package transport

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/preferences"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
)

// Sandboxed panel extensions (EXTENSIONS.md). Every RPC here is the owner's:
// none is on the agent, terminal, device or hook allowlists, and an
// extension's own credential reaches none of them (extension_auth.go).

var catalogEpoch = time.Now().UnixNano()

func catalogToken(snap power.ExtensionsSnapshot) string {
	return fmt.Sprintf("%x-%x", catalogEpoch, snap.Revision)
}

func (s *Service) ListExtensions(_ context.Context, r *pb.ListExtensionsRequest) (*pb.Extensions, error) {
	return listExtensions(s.Bench.Extensions(), r.KnownCatalog), nil
}

func listExtensions(extensions *power.Extensions, known string) *pb.Extensions {
	// Initial and explicit reads see edits immediately. Windows polling with
	// a token share the Runner's one-second scan (runner/power.go).
	if known == "" {
		snap, _ := extensions.Reload()
		return wireExtensions(snap)
	}
	snap := extensions.Snapshot()
	if catalogToken(snap) == known {
		return &pb.Extensions{CatalogToken: known}
	}
	return wireExtensions(snap)
}

func (s *Service) RecapConversation(ctx context.Context, r *pb.RecapConversationRequest) (*pb.ConversationRecap, error) {
	recap, err := s.Bench.RecapConversation(ctx, r.SessionId, r.KnownRevision, r.Rate, r.Attitude, r.DurationSeconds)
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.ConversationRecap{Revision: recap.Revision, Short: recap.Short, Medium: recap.Medium, Long: recap.Long}, nil
}

// StartLessonReview starts, or returns, the conversation that reviews a
// piece of work for lessons (runner/lesson_reviews.go).
func (s *Service) StartLessonReview(ctx context.Context, r *pb.StartLessonReviewRequest) (*pb.SessionResponse, error) {
	e, err := s.Bench.StartLessonReview(ctx, r.CollectionId, r.SessionId, r.Close)
	if e == nil {
		return nil, rpcError(err)
	}
	if err != nil {
		// The review stands without its brief: the person sees it and why.
		log.Printf("lesson review %s: %v", e.ID, err)
	}
	return s.sessionResponse(ctx, e)
}

func (s *Service) GetCloneProfile(ctx context.Context, r *pb.GetCloneProfileRequest) (*pb.CloneProfile, error) {
	p, suggestions, err := s.Bench.CloneProfile()
	if err != nil {
		return nil, rpcError(err)
	}
	var questions []runner.CloneQuestion
	var about []runner.AboutSuggestion
	if r.LearnFromHistory {
		learned, err := s.Bench.LearnCloneStyle(ctx)
		if err != nil {
			return nil, rpcError(err)
		}
		suggestions, questions, about = learned.Suggestions, learned.Questions, learned.About
	}
	profile := s.wireCloneProfile(p)
	for _, suggestion := range suggestions {
		// An older client reads the text; a Know Me page, where it came from.
		profile.Suggestions = append(profile.Suggestions, suggestion.Text)
		profile.Proposals = append(profile.Proposals, &pb.CloneSuggestion{Text: suggestion.Text, Section: suggestion.Section, CollectionId: suggestion.Workspace, SessionId: suggestion.Session, ConversationId: suggestion.Conversation, ConversationTitle: suggestion.Title})
	}
	for _, q := range questions {
		profile.Questions = append(profile.Questions, q.Question)
		profile.Interview = append(profile.Interview, &pb.CloneQuestion{Question: q.Question, Section: q.Section})
	}
	for _, a := range about {
		profile.AboutSuggestions = append(profile.AboutSuggestions, &pb.AboutSuggestion{Field: a.Field, Text: a.Text, Level: a.Level, Evidence: a.Evidence})
	}
	return profile, nil
}

func (s *Service) wireCloneProfile(p runner.CloneProfile) *pb.CloneProfile {
	on := !p.AutoAnswerOff
	out := &pb.CloneProfile{Style: p.Style, Testing: p.Testing, AskWhen: p.AskWhen, Revision: p.Revision, AboutYou: wireAbout(s.Bench.Preferences.Snapshot().About), AutoAnswer: &on}
	for _, id := range slices.Sorted(maps.Keys(p.Remembered)) {
		saved := p.Remembered[id]
		var values []string
		for _, key := range slices.Sorted(maps.Keys(saved.Answers)) {
			values = append(values, saved.Answers[key]...)
		}
		out.RememberedAnswers = append(out.RememberedAnswers, &pb.RememberedCloneAnswer{Id: id, Workspace: saved.Workspace, Question: saved.Question, Answer: strings.Join(values, ", ")})
	}
	for _, item := range p.Items {
		out.Preferences = append(out.Preferences, &pb.ClonePreference{Id: item.ID, Section: item.Section, Text: item.Text, Source: item.Source, CollectionId: item.Workspace, SessionId: item.Session, ConversationId: item.Conversation, ConversationTitle: item.Title, AddedAtUnixMillis: item.AddedAt})
	}
	activity, _ := s.Bench.CloneActivity()
	for _, a := range activity {
		out.Activity = append(out.Activity, &pb.CloneAnswerActivity{Id: a.ID, AtUnixMillis: a.At, CollectionId: a.Workspace, Workspace: a.WorkspaceName, SessionId: a.Session, ConversationId: a.Conversation, ConversationTitle: a.Title,
			Question: a.Question, Answer: a.Answer, Declined: a.Declined, Reason: a.Reason, PreferenceId: a.PreferenceID, RememberedId: a.RememberedID})
	}
	return out
}

func (s *Service) SaveCloneProfile(_ context.Context, r *pb.SaveCloneProfileRequest) (*pb.CloneProfile, error) {
	p := r.GetProfile()
	if p == nil {
		return nil, grpcError(codes.InvalidArgument, errors.New("profile required"))
	}
	save := runner.CloneSave{Profile: runner.CloneProfile{Style: p.Style, Testing: p.Testing, AskWhen: p.AskWhen, Revision: p.Revision}, Forget: r.ForgetAnswers, ForgetIDs: r.ForgetAnswerIds, AutoAnswer: p.AutoAnswer, Dismiss: r.DismissSuggestions}
	if r.Items {
		save.Profile.Items = []runner.ClonePreference{}
		for _, item := range p.Preferences {
			save.Profile.Items = append(save.Profile.Items, runner.ClonePreference{ID: item.Id, Section: item.Section, Text: item.Text, Source: item.Source, Workspace: item.CollectionId, Session: item.SessionId, Conversation: item.ConversationId, Title: item.ConversationTitle})
		}
	}
	// A save that does not know the profile keeps it.
	if p.AboutYou != nil {
		a := aboutOf(p.AboutYou)
		save.About = &a
		if r.ExpectedAboutYou != nil {
			old := aboutOf(r.ExpectedAboutYou)
			save.ExpectedAbout = &old
		}
	}
	saved, err := s.Bench.SaveCloneProfile(save)
	if errors.Is(err, preferences.ErrConflict) {
		return nil, grpcError(codes.Aborted, errors.New("About you changed while Know Me was open. Reopen Know Me to review the current profile."))
	}
	if err != nil {
		return nil, rpcError(err)
	}
	return s.wireCloneProfile(saved), nil
}

func (s *Service) ApproveExtension(_ context.Context, r *pb.ApproveExtensionRequest) (*pb.Extensions, error) {
	snap, err := s.Bench.Extensions().Approve(r.Id, r.Grants, r.Hosts)
	if err != nil {
		return nil, extensionError(err)
	}
	if r.Id == "workspace-instructions" {
		s.Bench.ReconcileWorkspaceInstructions()
	}
	return wireExtensions(snap), nil
}

func (s *Service) SetExtensionEnabled(_ context.Context, r *pb.SetExtensionEnabledRequest) (*pb.Extensions, error) {
	snap, err := s.Bench.Extensions().SetEnabled(r.Id, r.Enabled)
	if err != nil {
		return nil, extensionError(err)
	}
	if r.Id == "workspace-instructions" {
		s.Bench.ReconcileWorkspaceInstructions()
	}
	return wireExtensions(snap), nil
}

func (s *Service) RemoveExtension(_ context.Context, r *pb.RemoveExtensionRequest) (*pb.Extensions, error) {
	snap, err := s.Bench.Extensions().Remove(r.Id)
	if err != nil {
		return nil, extensionError(err)
	}
	if r.Id == "workspace-instructions" {
		s.Bench.ReconcileWorkspaceInstructions()
	}
	return wireExtensions(snap), nil
}

func (s *Service) InstallExampleExtension(_ context.Context, r *pb.InstallExampleExtensionRequest) (*pb.Extensions, error) {
	install := s.Bench.Extensions().InstallExample
	if r.ReplaceEdited {
		install = func(id string) (power.ExtensionsSnapshot, error) {
			return s.Bench.Extensions().ReplaceWithShipped(id, time.Now())
		}
	}
	snap, err := install(r.Example)
	if err != nil {
		return nil, extensionError(err)
	}
	return wireExtensions(snap), nil
}

func (s *Service) DiffShippedExtension(_ context.Context, r *pb.DiffShippedExtensionRequest) (*pb.ShippedExtensionDiff, error) {
	shipped, files, err := s.Bench.Extensions().ShippedDiff(r.Id)
	if err != nil {
		return nil, extensionError(err)
	}
	out := &pb.ShippedExtensionDiff{Id: r.Id, Name: shipped.Name, Version: shipped.Version}
	for _, f := range files {
		out.Files = append(out.Files, &pb.ShippedFileDiff{Path: f.Path, Change: f.Change, Installed: f.Installed, Shipped: f.Shipped, Binary: f.Binary})
	}
	return out, nil
}

func (s *Service) OpenExtensionPanel(_ context.Context, r *pb.OpenExtensionPanelRequest) (*pb.ExtensionPanelSession, error) {
	session, err := s.Bench.Extensions().Open(r.Id, r.Panel, r.Origin)
	if err != nil {
		return nil, extensionError(err)
	}
	return &pb.ExtensionPanelSession{Url: session.URL, ContentOrigin: session.ContentOrigin, Credential: session.Credential, Grants: session.Grants, Hosts: session.Hosts, Digest: session.Digest, Protocol: power.ExtensionProtocol}, nil
}

func extensionError(err error) error {
	var refused *power.ExtensionError
	switch {
	case errors.Is(err, power.ErrNoExtension):
		return grpcError(codes.NotFound, errors.New("there is no such extension in the extensions folder"))
	case errors.As(err, &refused):
		return grpcError(codes.FailedPrecondition, err)
	}
	return rpcError(err)
}

func wireExtensions(snap power.ExtensionsSnapshot) *pb.Extensions {
	out := &pb.Extensions{CatalogToken: catalogToken(snap), Directory: snap.Dir, Revision: snap.Revision, Protocol: power.ExtensionProtocol}
	for _, e := range snap.Extensions {
		m := e.Manifest
		w := &pb.Extension{Id: e.ID, Name: m.Name, Version: m.Version, Description: m.Description, Author: m.Author, Homepage: m.Homepage, Path: e.Path, State: e.State,
			Listing: &pb.ExtensionListing{Category: m.Category, Keywords: m.Keywords, Caption: m.Caption, PreviewJpeg: e.PreviewJPEG}, Grants: m.Grants, Hosts: m.Hosts, ApprovedGrants: e.ApprovedGrants, ApprovedHosts: e.ApprovedHosts, Error: e.Err, Digest: e.Digest}
		if !e.ApprovedAt.IsZero() && e.ApprovedAt.UnixMilli() > 0 {
			w.ApprovedAtUnixMillis = e.ApprovedAt.UnixMilli()
		}
		for _, p := range m.Panels {
			w.Panels = append(w.Panels, &pb.ExtensionPanel{Id: p.ID, Title: p.Title, Icon: p.Icon, Entry: p.Entry, Description: p.Description})
		}
		if p := m.AccountPolicy; p != nil {
			w.AccountPolicy = &pb.ExtensionAccountPolicy{Providers: p.Providers, SwitchOnLimit: p.SwitchOnLimit, Accounts: p.Accounts, ContinueIn: p.ContinueIn}
		}
		if u := e.ShippedUpdate; u != nil {
			w.ShippedUpdate = &pb.ExtensionShippedUpdate{Name: u.Name, Version: u.Version}
		}
		for _, i := range e.Issues {
			w.Issues = append(w.Issues, &pb.UserActionIssue{Path: i.Path, Line: uint32(i.Line), Message: i.Message, Severity: i.Severity})
		}
		out.Extensions = append(out.Extensions, w)
	}
	for _, r := range snap.Retired {
		out.Retired = append(out.Retired, &pb.RetiredExtension{Id: r.ID, Name: r.Name, Edited: r.Edited, KeptAt: r.KeptAt, RetiredAtUnixMillis: r.RetiredAt})
	}
	for _, u := range snap.Updated {
		out.Updated = append(out.Updated, &pb.UpdatedExtension{Id: u.ID, OldName: u.OldName, OldVersion: u.OldVersion, Name: u.Name, Version: u.Version, NeedsApproval: u.NeedsApproval, UpdatedAtUnixMillis: u.UpdatedAt})
	}
	for _, x := range power.ExtensionExamples() {
		installed := slices.ContainsFunc(snap.Extensions, func(e power.ExtensionInfo) bool { return e.ID == x.ID })
		out.Examples = append(out.Examples, &pb.ExtensionExample{Id: x.ID, Name: x.Name, Description: x.Description, Installed: installed, Listing: &pb.ExtensionListing{Category: x.Category, Keywords: x.Keywords, Caption: x.Caption, PreviewJpeg: x.PreviewJPEG}})
	}
	return out
}

func (s *Service) InstallGithubExtension(ctx context.Context, r *pb.InstallGithubExtensionRequest) (*pb.InstallGithubExtensionResponse, error) {
	id, snap, err := s.Bench.Extensions().InstallGithub(ctx, r.Repository, r.Commit, r.Directory)
	if err != nil {
		return nil, extensionError(err)
	}
	return &pb.InstallGithubExtensionResponse{Id: id, Catalog: wireExtensions(snap)}, nil
}
