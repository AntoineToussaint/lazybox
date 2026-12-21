package codex

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/adapters/jsonl"
)

// SecondOpinion has its own process, with no session host, journal or resume path.
func (a Adapter) SecondOpinion(ctx context.Context, o agent.Open, prompt string, emit func(string) error, usage func(agent.Event) error) error {
	t := newTitler(codexProgram(a.Binary), o, nil)
	p, err := jsonl.Start(ctx, t.binary, t.args, t.env, t.cwd)
	if err != nil {
		return err
	}
	defer p.Close()
	if _, err = p.Call(ctx, "initialize", map[string]any{"clientInfo": map[string]string{"name": "lazybox_opinion", "title": "Second opinion", "version": "0.1.0"}, "capabilities": map[string]any{"experimentalApi": true}}); err != nil {
		return err
	}
	if err = p.Notify("initialized", map[string]any{}); err != nil {
		return err
	}
	config, err := restrictedConfig(ctx, p, o.Cwd, "low")
	if err != nil {
		return err
	}
	config["project_doc_max_bytes"] = 0
	config["developer_instructions"] = ""
	config["features.memories"] = false
	config["features.plugins"] = false
	config["features.skills"] = false
	config["features.code_mode"] = false
	config["features.js_repl"] = false
	config["features.hooks"] = false
	config["memories.use_memories"] = false
	config["memories.generate_memories"] = false
	start := map[string]any{"cwd": o.Cwd, "ephemeral": true, "approvalPolicy": "never", "sandbox": "read-only", "baseInstructions": o.Context, "config": config}
	if o.Model != "" {
		start["model"] = o.Model
	}
	data, err := p.Call(ctx, "thread/start", start)
	if err != nil {
		return err
	}
	var result struct {
		Thread struct{ ID string }
		Model  string
	}
	if json.Unmarshal(data, &result) != nil || result.Thread.ID == "" {
		return errors.New("missing opinion thread")
	}
	if result.Model == "" {
		result.Model = o.Model
	}
	id := result.Thread.ID
	if _, err = p.Call(ctx, "turn/start", map[string]any{"threadId": id, "input": []any{map[string]string{"type": "text", "text": prompt}}}); err != nil {
		return err
	}
	streamed := false
	for {
		m, err := p.Receive(ctx)
		if err != nil {
			return err
		}
		if len(m.ID) > 0 {
			_ = p.Reject(m.ID, "no tools in a second opinion")
			continue
		}
		var v struct {
			ThreadID, Delta string
			Item            struct{ Type, Text string }
			Turn            struct{ Status string }
			WillRetry       bool
		}
		if json.Unmarshal(m.Params, &v) != nil || v.ThreadID != id {
			continue
		}
		switch m.Method {
		case "thread/tokenUsage/updated":
			var info struct{ TurnID string }
			_ = json.Unmarshal(m.Params, &info)
			if err = usage(agent.Event{Type: "usage", TurnID: info.TurnID, Data: withModel(m.Params, result.Model)}); err != nil {
				return err
			}
		case "item/agentMessage/delta":
			if v.Delta != "" {
				if err = emit(v.Delta); err != nil {
					return err
				}
				streamed = true
			}
		case "item/completed":
			if v.Item.Type == "agentMessage" && !streamed && v.Item.Text != "" {
				if err = emit(v.Item.Text); err != nil {
					return err
				}
			}
		case "turn/completed":
			if v.Turn.Status != "completed" {
				return errors.New("opinion incomplete")
			}
			return nil
		case "error":
			if !v.WillRetry {
				return errors.New("opinion failed")
			}
		}
	}
}
