package claude

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/adapters/jsonl"
)

// SecondOpinion uses a dedicated worker. It never opens a conversation.
func (a Adapter) SecondOpinion(ctx context.Context, o agent.Open, prompt string, emit func(string) error, usage func(agent.Event) error) error {
	node := a.Node
	if node == "" {
		node = "node"
	}
	if a.Worker == "" {
		return errors.New("Claude worker unavailable")
	}
	p, err := jsonl.StartWith(ctx, node, []string{a.Worker}, GatewayEnv(o.Gateway, o.Env), o.Cwd, jsonl.Options{Unmatched: true})
	if err != nil {
		return err
	}
	defer p.Close()
	id := p.NewID()
	if err = p.Request(id, "second_opinion", map[string]string{"cwd": o.Cwd, "binary": a.Binary, "model": o.Model, "instructions": o.Context, "prompt": prompt}); err != nil {
		return err
	}
	for {
		m, err := p.Receive(ctx)
		if err != nil {
			return err
		}
		if string(m.ID) == string(id) {
			if len(m.Error) > 0 {
				return errors.New("Claude opinion failed")
			}
			return nil
		}
		if m.Method == "opinion_usage" {
			if err = usage(agent.Event{Type: "usage", Data: m.Params}); err != nil {
				return err
			}
		}
		if m.Method == "opinion_delta" {
			var delta string
			if err = json.Unmarshal(m.Params, &delta); err != nil {
				return err
			}
			if err = emit(delta); err != nil {
				return err
			}
		}
	}
}
