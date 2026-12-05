package runner

import (
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/extensiontest"

	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/availability"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/modelcatalog"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/telemetry"
)

// A model only the feed knows is named, resolved and priced without a new
// Runner; the Runner configuration's price still wins over the feed's.
func TestAFeedModelIsListedResolvedAndPriced(t *testing.T) {
	b := &Bench{}
	if _, err := availability.ResolveModel(b.Models.Get(), "claude", "Opus 9"); err == nil {
		t.Fatal("the built-in catalog knows a model that does not exist")
	}
	feed, err := modelcatalog.Parse([]byte(`{"schema":1,"models":[{"provider":"claude","id":"claude-opus-9","name":"Opus 9","price":{"version":"feed","input":7000,"output":9000}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	b.Models.Set(feed)
	if got, err := availability.ResolveModel(b.Models.Get(), "claude", "Opus 9"); err != nil || got != "claude-opus-9" {
		t.Fatalf("resolved %q, %v", got, err)
	}
	rates := b.basePrices()
	if rates["claude/claude-opus-9"].Input != 7000 || rates["claude/claude-opus-5-5"].Input != 4000 {
		t.Fatalf("rates: %+v", rates)
	}
	b.Config.MeterPrices = telemetry.RateCard{"claude/claude-opus-9": {Version: "mine", Input: 1, Output: 1}}
	if got := b.basePrices()["claude/claude-opus-9"].Version; got != "mine" {
		t.Fatalf("the configured price lost to %q", got)
	}
}

// Only an approved, running extension names a feed.
func TestOnlyAnApprovedExtensionNamesTheFeed(t *testing.T) {
	b := &Bench{}
	if b.modelCatalogFeed() != "" {
		t.Fatal("a feed without extensions")
	}
	dir := filepath.Join(t.TempDir(), "extensions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	extensiontest.Install(t, dir, "model-catalog")
	b.power.Extensions = power.NewExtensions(dir, filepath.Join(t.TempDir(), "extensions.json"))
	t.Cleanup(b.power.Extensions.Close)
	if b.modelCatalogFeed() != "" {
		t.Fatal("a feed nobody approved")
	}
	info, _ := b.power.Extensions.Snapshot().Find("model-catalog")
	if _, err := b.power.Extensions.Approve("model-catalog", info.Manifest.Grants, info.Manifest.Hosts); err != nil {
		t.Fatal(err)
	}
	if b.modelCatalogFeed() == "" {
		t.Fatal("the approved feed is not used")
	}
}

// A model chosen by its ID stays that model when the feed changes: a later feed
// whose ID normalizes to the same key never takes over a saved conversation.
func TestASavedModelIDSurvivesAFeedThatRenamesIt(t *testing.T) {
	ctx := context.Background()
	b, err := New(Config{State: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	fake := &agenttest.Adapter{}
	b.Adapters["claude"] = fake
	feed := func(id string) *modelcatalog.Catalog {
		c, err := modelcatalog.Parse([]byte(`{"schema":1,"models":[{"provider":"claude","id":"` + id + `","name":"Opus 9.1"}]}`))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	b.Models.Set(feed("claude-opus-9.1"))
	e, err := b.OpenEmptyWorkspace("claude-default", accounts.Options{Model: "claude-opus-9.1", ModelTyped: true}, "direct")
	if err != nil {
		t.Fatal(err)
	}
	if e.Options.Model != "claude-opus-9.1" || e.Options.ModelTyped {
		t.Fatalf("opened with %+v", e.Options)
	}
	if _, err = e.Engine.Apply(ctx, agent.Operation{ID: "one", Kind: agent.Message, Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	<-fake.Session.Applied
	fake.Session.Events <- agent.Event{Type: "message_delta", Text: "hi", SessionID: "native-thread"}
	fake.Session.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	waitHistory(t, func() bool { return e.Engine.Snapshot().Reference != "" && !e.Engine.Snapshot().Busy })
	if err = e.Engine.Close(); err != nil {
		t.Fatal(err)
	}
	// The next feed lists the same model under another ID with the same key.
	b.Models.Set(feed("claude-opus-9-1"))
	resumed, err := b.Resume(ctx, e.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if resumed.Options.Model != "claude-opus-9.1" || fake.Session.Open.Model != "claude-opus-9.1" {
		t.Fatalf("resumed on %q, started with %q", resumed.Options.Model, fake.Session.Open.Model)
	}
	// No model is the agent's default, as before.
	if got, err := availability.LiteralModel("  "); err != nil || got != "" {
		t.Fatalf("no model: %q %v", got, err)
	}
	// Typed, the same text is a name the current feed resolves.
	if got, err := availability.ResolveModel(b.Models.Get(), "claude", "claude-opus-9.1"); err != nil || got != "claude-opus-9-1" {
		t.Fatalf("typed: %q %v", got, err)
	}
}
