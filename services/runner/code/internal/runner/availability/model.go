package availability

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/modelcatalog"
)

var claudeVersionedShorthand = regexp.MustCompile(`^(?:opus|sonnet|haiku|fable)[ .-]+[0-9]+(?:[ .-]+[0-9]+)*$`)

// Codex lists versioned families as gpt-6.3-astra, while people and agents
// also write Astra 6.3 or astra-6.3.
var codexShorthand = regexp.MustCompile(`^([a-z]+)[ -]+([0-9]+(?:\.[0-9]+)?)$`)

// dottedClaude is a Claude ID written with the name's dot ("claude-fable-5.2").
var dottedClaude = regexp.MustCompile(`^claude-[a-z]+-[0-9]+\.[0-9]+$`)

// ResolveModel maps a model's name, or a versioned shorthand of it, to its
// provider ID: the catalog's names, then the built-in ones, so a name this
// build knows still works when a feed no longer lists it.
//
// What is not written as a name (an exact ID, an alias, another backend's ID)
// is returned as it is, whatever the catalog says: a saved conversation's
// model is resolved again when it resumes, and no catalog may change it.
func ResolveModel(catalog *modelcatalog.Catalog, provider, requested string) (string, error) {
	model := strings.TrimSpace(requested)
	if model == "" {
		return "", nil
	}
	if catalog.Has(provider, model) {
		return model, agent.ValidModel(model)
	}
	if provider == "codex" {
		if parts := codexShorthand.FindStringSubmatch(strings.ToLower(model)); parts != nil && parts[1] != "gpt" {
			id := "gpt-" + parts[2] + "-" + parts[1]
			if catalog.Has(provider, id) || modelcatalog.Builtin().Has(provider, id) {
				return id, nil
			}
		}
	}
	if !writtenAsName(provider, model) {
		return model, agent.ValidModel(model)
	}
	key := modelcatalog.Key(model)
	for _, known := range []*modelcatalog.Catalog{catalog, modelcatalog.Builtin()} {
		for _, choice := range known.Choices(provider) {
			if key == modelcatalog.Key(choice.Value) || key == modelcatalog.Key(choice.DisplayName) {
				return choice.Value, nil
			}
		}
	}
	if provider == "claude" && claudeVersionedShorthand.MatchString(strings.ToLower(model)) {
		return "", fmt.Errorf("%w: %q is not a known Claude model name; choose from the model picker or use the full provider ID", agent.ErrInvalidModel, model)
	}
	return model, agent.ValidModel(model)
}

// LiteralModel is a model ID kept exactly as it was chosen or saved: no
// catalog, now or later, may turn it into another model.
func LiteralModel(model string) (string, error) {
	model = strings.TrimSpace(model)
	if model == "" {
		return "", nil // the agent's default model
	}
	return model, agent.ValidModel(model)
}

// writtenAsName reports whether text is a model's name rather than an ID:
// several words, a versioned Claude shorthand or dotted ID, or a GPT name in
// capitals ("GPT-6.1-Sol"; its ID is lowercase).
func writtenAsName(provider, text string) bool {
	if len(strings.Fields(text)) > 1 {
		return true
	}
	lower := strings.ToLower(text)
	switch provider {
	case "claude":
		return claudeVersionedShorthand.MatchString(lower) || dottedClaude.MatchString(lower)
	case "codex":
		return lower != text && strings.HasPrefix(lower, "gpt-")
	}
	return false
}
