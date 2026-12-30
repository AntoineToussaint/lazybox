package transport

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/preferences"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/reviews"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/telemetry"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	petname "github.com/dustinkirkland/golang-petname"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/encoding/protojson"
)

// GetClaudeAuth reports how Claude agents authenticate; never the key.
func (s *Service) GetClaudeAuth(context.Context, *pb.InfoRequest) (*pb.ClaudeAuth, error) {
	auth, err := s.Bench.ClaudeAuth()
	if err != nil {
		return nil, rpcError(err)
	}
	return wireClaudeAuth(auth), nil
}

// SetClaudeApiKey saves or forgets the Anthropic API key.
func (s *Service) SetClaudeApiKey(_ context.Context, r *pb.SetClaudeApiKeyRequest) (*pb.ClaudeAuth, error) {
	auth, err := s.Bench.SetClaudeAPIKey(strings.TrimSpace(r.ApiKey), r.Clear)
	r.ApiKey = ""
	if err != nil {
		return nil, grpcError(codes.InvalidArgument, err)
	}
	return wireClaudeAuth(auth), nil
}

func wireClaudeAuth(a runner.ClaudeAuth) *pb.ClaudeAuth {
	return &pb.ClaudeAuth{ApiKeySet: a.APIKeySet, ApiKeyHint: a.APIKeyHint, CloudProvider: a.CloudProvider}
}

func (s *Service) GetRunnerSettings(context.Context, *pb.InfoRequest) (*pb.RunnerSettings, error) {
	d, rates := s.Bench.Preferences.SnapshotRates()
	dev := d.Developer
	developer := &pb.DeveloperSettings{Mode: firstNonEmptyString(dev.Mode, "default"), DefaultEnabled: dev.DefaultEnabled, ArtifactStyle: dev.Style, FeedbackWorkspace: dev.Workspace}
	for _, e := range preferences.Experiments() {
		developer.Experiments = append(developer.Experiments, &pb.Experiment{Id: e.ID, Title: e.Title, Description: e.Description, Graduation: e.Graduation, Enabled: dev.Selected(e), DefaultEnabled: e.Default})
	}
	w := &pb.RunnerSettings{Developer: developer, Revision: d.Revision, Naming: d.Naming, Permission: d.Permission, Context: d.Context, ClaudeContext: d.ClaudeContext, CodexContext: d.CodexContext, ProcessBackend: d.ProcessBackend, RotationExcludedProfileIds: d.RotationExcluded, ClaudeAiConnectors: d.ClaudeAIConnectors, PlainTitles: d.PlainTitles, StructuredMemory: d.StructuredMemory, IgnoreLocalMcpServers: d.IgnoreLocalMCP, SuggestedName: petname.Generate(3, "-"),
		ClaudeSubscriptionSignIn: d.ClaudeSubscriptionSignIn, ClaudeSignInCarriedOver: d.ClaudeSignInCarriedOver, Notices: d.Notices, AutomaticSwitchingProviders: s.Bench.AutomaticSwitchingProviders(),
		Review:   &pb.ReviewSettings{Reviewer: d.Review.Reviewer, Template: d.Review.Template, AutoStart: d.Review.AutoStart, DefaultTemplate: reviews.DefaultTemplate, Loop: firstNonEmptyString(d.Review.Loop, reviews.LoopAuto), MaxRounds: uint32(reviews.ClampRounds(d.Review.MaxRounds)), ReviewerMode: d.Review.ReviewerModeOf(), ReviewerModel: d.Review.ReviewerModel},
		AboutYou: wireAbout(d.About), SkillSources: wireSkillSources(s.Bench.SkillSources(), s.Bench.PersonalSkills())}
	// A proposal store that cannot be read costs the suggestions, not the settings.
	if proposals, err := s.Bench.AboutProposals(); err == nil {
		for _, p := range proposals {
			w.AboutSuggestions = append(w.AboutSuggestions, wireAboutProposal(p))
		}
	}
	if ext := s.Bench.Extensions(); ext != nil {
		if notice := ext.DiskPressureNotice(); notice != "" {
			w.Notices = append(w.Notices, notice)
		}
	}
	for key, r := range rates {
		provider, model, _ := strings.Cut(key, "/")
		_, custom := d.Prices[key]
		w.Prices = append(w.Prices, &pb.ModelPrice{Provider: provider, Model: model, Input: r.Input, Output: r.Output, CacheRead: r.CacheRead, CacheWrite5M: r.CacheWrite5m, CacheWrite1H: r.CacheWrite1h, MaxInput: r.MaxInput, Version: r.Version, Custom: custom})
	}
	sort.Slice(w.Prices, func(i, j int) bool {
		return w.Prices[i].Provider+"/"+w.Prices[i].Model < w.Prices[j].Provider+"/"+w.Prices[j].Model
	})
	return w, nil
}
func settingsError(err error) error {
	if errors.Is(err, preferences.ErrConflict) {
		return grpcError(codes.Aborted, err)
	}
	return rpcError(err)
}
func (s *Service) SaveRunnerSettings(ctx context.Context, r *pb.RunnerSettings) (*pb.RunnerSettings, error) {
	// A client that does not know the review settings keeps them.
	review := s.Bench.Preferences.Snapshot().Review
	if r.Review != nil {
		review = preferences.Review{Reviewer: r.Review.Reviewer, Template: strings.TrimSpace(r.Review.Template), AutoStart: r.Review.AutoStart, Loop: r.Review.Loop, MaxRounds: int(r.Review.MaxRounds), ReviewerMode: r.Review.ReviewerMode, ReviewerModel: strings.TrimSpace(r.Review.ReviewerModel)}
		// The default is stored as none, never as a choice: the page shows it
		// and saves what it shows, and a later default must still reach them.
		if review.Loop == reviews.LoopAuto {
			review.Loop = ""
		}
		// The other agent or the same one names no reviewer: a stale one is not kept.
		if review.ReviewerMode == preferences.ReviewerOther || review.ReviewerMode == preferences.ReviewerSame {
			review.Reviewer, review.ReviewerModel = "", ""
		}
	}
	// A client that does not know the profile keeps it.
	about := s.Bench.Preferences.Snapshot().About
	if r.AboutYou != nil {
		about = aboutOf(r.AboutYou)
	}
	// A client that does not know the skill sources keeps them.
	sources := s.Bench.Preferences.Snapshot().SkillSources
	if r.SkillSources != nil {
		asked := make([]preferences.SkillSource, 0, len(r.SkillSources.Sources))
		for _, source := range r.SkillSources.Sources {
			asked = append(asked, preferences.SkillSource{Path: source.Path, Skills: source.Skills})
		}
		var err error
		if sources, err = s.Bench.ResolveSkillSources(asked); err != nil {
			return nil, grpcError(codes.InvalidArgument, err)
		}
	}
	// A save dismisses notices it leaves out and never adds one; the
	// migration that raised them is the Runner's, not the client's.
	current := s.Bench.Preferences.Snapshot()
	memory := r.StructuredMemory
	if memory == "" {
		memory = current.StructuredMemory
	}
	notices := []string{}
	for _, id := range current.Notices {
		if slices.Contains(r.Notices, id) {
			notices = append(notices, id)
		}
	}
	dev := current.Developer
	if v := r.Developer; v != nil {
		dev.Mode, dev.Style, dev.Workspace = v.Mode, v.ArtifactStyle, v.FeedbackWorkspace
		if dev.Choices == nil {
			dev.Choices = make(map[string]bool)
		}
		for _, opt := range v.Experiments {
			experiments := preferences.Experiments()
			i := slices.IndexFunc(experiments, func(e preferences.Experiment) bool { return e.ID == opt.GetId() })
			if i < 0 {
				return nil, grpcError(codes.InvalidArgument, errors.New("unknown experiment"))
			}
			if opt.Enabled == experiments[i].Default {
				delete(dev.Choices, opt.Id)
			} else {
				dev.Choices[opt.Id] = opt.Enabled
			}
		}
		if dev.Workspace != "" && (dev.Workspace != current.Developer.Workspace || dev.Enabled(preferences.Feedback) && !current.Developer.Enabled(preferences.Feedback)) {
			if s.Bench.Collections == nil {
				return nil, grpcError(codes.FailedPrecondition, errors.New("workspaces unavailable"))
			}
			ws, err := s.Bench.Collections.Get(dev.Workspace)
			if err != nil || ws.State != "ready" {
				return nil, grpcError(codes.InvalidArgument, errors.New("choose an active feedback workspace"))
			}
		}
	}
	err := s.Bench.Preferences.Save(preferences.Data{Developer: dev, Revision: r.Revision, Naming: r.Naming, Permission: r.Permission, Context: r.Context, ClaudeContext: r.ClaudeContext, CodexContext: r.CodexContext, ProcessBackend: r.ProcessBackend, RotationExcluded: r.RotationExcludedProfileIds, ClaudeAIConnectors: r.ClaudeAiConnectors, PlainTitles: r.PlainTitles, StructuredMemory: memory, IgnoreLocalMCP: r.IgnoreLocalMcpServers,
		ClaudeSubscriptionSignIn: r.ClaudeSubscriptionSignIn, ClaudeSignInCarriedOver: current.ClaudeSignInCarriedOver && r.ClaudeSubscriptionSignIn, Notices: notices, Migration: current.Migration, Review: review, About: about, SkillSources: sources})
	if err != nil {
		return nil, settingsError(err)
	}
	return s.GetRunnerSettings(ctx, &pb.InfoRequest{})
}
func (s *Service) SetModelPrice(ctx context.Context, r *pb.SetModelPriceRequest) (*pb.RunnerSettings, error) {
	p := r.Price
	if p == nil {
		return nil, rpcError(errors.New("model price required"))
	}
	rate := telemetry.Rate{Input: p.Input, Output: p.Output, CacheRead: p.CacheRead, CacheWrite5m: p.CacheWrite5M, CacheWrite1h: p.CacheWrite1H, MaxInput: p.MaxInput}
	if err := s.Bench.Preferences.SetRate(r.Revision, p.Provider+"/"+p.Model, rate, r.Remove); err != nil {
		return nil, settingsError(err)
	}
	return s.GetRunnerSettings(ctx, &pb.InfoRequest{})
}

// wireSkillSources always answers the message, empty included: a client
// that knows skill sources sends it back, and one that does not never does.
func wireSkillSources(views []runner.SkillSourceView, personal []accounts.SourceSkill) *pb.SkillSources {
	w := &pb.SkillSources{}
	for _, skill := range personal {
		w.Personal = append(w.Personal, &pb.SourceSkill{Name: skill.Name, Description: skill.Description, Own: true})
	}
	for _, view := range views {
		source := &pb.SkillSource{Path: view.Path, Skills: view.Skills, Problem: view.Problem}
		for _, skill := range view.Available {
			source.Available = append(source.Available, &pb.SourceSkill{Name: skill.Name, Description: skill.Description, Own: slices.Contains(view.Own, skill.Name)})
		}
		w.Sources = append(w.Sources, source)
	}
	return w
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func wireAbout(a preferences.About) *pb.AboutYou {
	w := &pb.AboutYou{Background: a.Background, Strengths: a.Strengths, Growing: a.Growing, Communication: a.Communication, Stale: a.Stale(time.Now())}
	if !a.ReviewedAt.IsZero() {
		w.ReviewedAt = a.ReviewedAt.Unix()
	}
	for _, e := range a.Expertise {
		x := &pb.Expertise{Area: e.Area, Level: e.Level}
		if !e.Since.IsZero() {
			x.Since = e.Since.Unix()
		}
		w.Expertise = append(w.Expertise, x)
	}
	for _, l := range a.Lines {
		w.Lines = append(w.Lines, &pb.AboutLine{Field: l.Field, Text: l.Text, Since: l.Since.Unix()})
	}
	return w
}

func wireAboutProposal(p runner.AboutProposal) *pb.AboutSuggestion {
	return &pb.AboutSuggestion{Field: p.Field, Text: p.Text, Level: p.Level, Evidence: p.Evidence, Id: p.ID, Source: p.Source, Reason: p.Reason}
}

func (s *Service) ProposeAboutYou(ctx context.Context, r *pb.ProposeAboutYouRequest) (*pb.AboutSuggestion, error) {
	if r.SessionId == "" {
		return nil, grpcError(codes.InvalidArgument, errors.New("session required"))
	}
	p, err := s.Bench.ProposeAbout(ctx, r.SessionId, runner.AboutSuggestion{Field: r.Field, Text: r.Text, Level: r.Level, Evidence: r.Evidence}, r.Reason)
	if errors.Is(err, runner.ErrAboutProposal) {
		return nil, grpcError(codes.InvalidArgument, err)
	}
	if err != nil {
		return nil, rpcError(err)
	}
	return wireAboutProposal(p), nil
}

func (s *Service) AcceptAboutSuggestions(ctx context.Context, r *pb.AcceptAboutSuggestionsRequest) (*pb.RunnerSettings, error) {
	if err := s.Bench.AcceptAboutProposals(r.Ids); err != nil {
		return nil, rpcError(err)
	}
	return s.GetRunnerSettings(ctx, &pb.InfoRequest{})
}

// aboutProposalEvent is a waiting proposal as a session's pending entry, so
// it shows in the conversation and the inbox: the proposal is the entry's
// provider data.
func aboutProposalEvent(p runner.AboutProposal) *pb.AgentEvent {
	data, _ := protojson.Marshal(wireAboutProposal(p))
	return &pb.AgentEvent{Type: "profile_proposal", RequestId: p.ID, Text: "Add to your profile: " + p.Text, ProviderDataJson: data}
}

func (s *Service) DismissAboutSuggestions(ctx context.Context, r *pb.DismissAboutSuggestionsRequest) (*pb.RunnerSettings, error) {
	if err := s.Bench.DismissAboutProposals(r.Ids); err != nil {
		return nil, rpcError(err)
	}
	return s.GetRunnerSettings(ctx, &pb.InfoRequest{})
}

// aboutOf is the profile a client saves, trimmed: blank areas are dropped.
func aboutOf(w *pb.AboutYou) preferences.About {
	a := preferences.About{Confirm: w.Confirm, Background: strings.TrimSpace(w.Background), Strengths: strings.TrimSpace(w.Strengths), Growing: strings.TrimSpace(w.Growing), Communication: strings.TrimSpace(w.Communication)}
	for _, e := range w.Expertise {
		if area := strings.TrimSpace(e.GetArea()); area != "" {
			a.Expertise = append(a.Expertise, preferences.Expertise{Area: area, Level: e.GetLevel()})
		}
	}
	return a
}
