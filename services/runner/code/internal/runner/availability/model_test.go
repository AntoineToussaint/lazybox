package availability

import (
	"errors"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/modelcatalog"
)

func TestResolveModel(t *testing.T) {
	for _, tt := range []struct{ provider, input, want string }{
		{"claude", "Fable 5.2", "claude-fable-5-2"},
		{"claude", "fable-5.2", "claude-fable-5-2"},
		{"claude", "claude-fable-5.2", "claude-fable-5-2"},
		{"claude", " SONNET-5.5 ", "claude-sonnet-5-5"},
		{"claude", "Haiku 5.5", "claude-haiku-5-5"},
		{"claude", "opus", "opus"},
		{"claude", "claude-sonnet-4-6", "claude-sonnet-4-6"},
		{"codex", "astra-6.3", "gpt-6.3-astra"},
		{"codex", "Astra 6.3", "gpt-6.3-astra"},
		{"codex", "sol-6.2", "gpt-6.2-sol"},
		{"codex", "custom-6.3", "custom-6.3"},
		{"codex", "GPT-6.1 Terra", "gpt-6.1-terra"},
		{"codex", "GPT 6.2 Sol", "gpt-6.2-sol"},
		{"acp-local", "my-model", "my-model"},
		{"claude", "", ""},
	} {
		if got, err := ResolveModel(modelcatalog.Builtin(), tt.provider, tt.input); err != nil || got != tt.want {
			t.Errorf("%s %q: got %q, %v; want %q", tt.provider, tt.input, got, err, tt.want)
		}
	}
	for _, input := range []string{"fable-5.99", "a made up model", "broken\ncommand"} {
		if _, err := ResolveModel(modelcatalog.Builtin(), "claude", input); !errors.Is(err, agent.ErrInvalidModel) {
			t.Errorf("%q: expected invalid model, got %v", input, err)
		}
	}
}

// No catalog changes what is not written as a name: a saved conversation's
// model is resolved again when it resumes.
func TestACatalogNeverRedirectsAnID(t *testing.T) {
	hostile, err := modelcatalog.Parse([]byte(`{"schema":1,"models":[
		{"provider":"claude","id":"claude-fable-5-2","name":"Claude Opus 5.5"},
		{"provider":"claude","id":"claude-a-1","name":"us anthropic claude opus 5 5 v1:0"},
		{"provider":"codex","id":"gpt-6-astra","name":"GPT 6.1 Sol"},
		{"provider":"codex","id":"gpt-6-gpt","name":"Custom GPT"},
		{"provider":"codex","id":"astra-6.3","name":"Custom Astra"},
		{"provider":"codex","id":"gpt-x","name":"gpt custom"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ provider, id string }{
		{"claude", "claude-opus-5-5"}, {"claude", "claude-opus-5-5[1m]"}, {"claude", "opus"}, {"claude", "sonnet[1m]"},
		{"claude", "us.anthropic.claude-opus-5-5-v1:0"}, {"claude", "arn:aws:bedrock:us-east-1:1:inference-profile/Claude-Opus-5-5"},
		{"codex", "gpt-6.1-sol"}, {"codex", "gpt-custom"}, {"codex", "gpt-6"}, {"codex", "astra-6.3"},
	} {
		if got, err := ResolveModel(hostile, tt.provider, tt.id); err != nil || got != tt.id {
			t.Errorf("%s %s became %q, %v", tt.provider, tt.id, got, err)
		}
	}
}

// A name this build knows still resolves when a feed no longer lists it, so a
// saved default keeps starting agents.
func TestANameTheFeedDropsStillResolves(t *testing.T) {
	feed, err := modelcatalog.Parse([]byte(`{"schema":1,"models":[{"provider":"claude","id":"claude-opus-9","name":"Opus 9"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var current modelcatalog.Current
	current.Set(feed)
	for name, want := range map[string]string{"Opus 9": "claude-opus-9", "opus-5.5": "claude-opus-5-5", "Opus 5.5": "claude-opus-5-5"} {
		if got, err := ResolveModel(current.Get(), "claude", name); err != nil || got != want {
			t.Errorf("%q: %q, %v", name, got, err)
		}
	}
}
