package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/legacymissions"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/missionv2"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/snippets"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
)

// <State>/work holds the Runner-wide prompt log and the retired legacy
// mission logs, which are only read (internal/legacymissions). Planned
// missions keep their own journals (internal/missionv2).
func (b *Bench) openWork() error {
	dir := filepath.Join(b.Config.State, "work")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	legacy, err := legacymissions.Open(dir)
	if err != nil {
		return err
	}
	prompts, err := work.OpenPrompts(filepath.Join(dir, "prompts.jsonl"))
	if err != nil {
		return err
	}
	planned, err := missionv2.Open(b.Config.State)
	if err != nil {
		_ = prompts.Close()
		return err
	}
	b.Planned, b.Legacy, b.Prompts = planned, legacy, prompts
	if err := b.openDelivery(); err != nil {
		_ = prompts.Close()
		_ = planned.Close()
		b.Planned, b.Legacy, b.Prompts = nil, nil, nil
		return err
	}
	return nil
}

func (b *Bench) closeWork() error {
	var errs []error
	if b.Planned != nil {
		errs = append(errs, b.Planned.Close())
	}
	if b.Prompts != nil {
		errs = append(errs, b.Prompts.Close())
	}
	if b.Delivery != nil {
		errs = append(errs, b.Delivery.Close())
	}
	return errors.Join(errs...)
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// RememberSnippets keeps the catalog the person last listed, to record which
// snippet a message was and the chain it offers next.
func (b *Bench) SnippetCatalog() snippets.Command {
	cfg := b.Config
	return snippets.Command{Binary: cfg.SnippetCommand, Directory: cfg.SnippetDirectory, Packs: cfg.SnippetPacks, SavedPack: filepath.Join(cfg.State, "saved-snippets.yaml")}
}

func (b *Bench) ruleSnippet(ctx context.Context, key string) (string, error) {
	entries, err := b.SnippetCatalog().List(ctx)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.Key == key {
			return entry.Body, nil
		}
	}
	return "", fmt.Errorf("unknown snippet %q", key)
}

func (b *Bench) RememberSnippets(entries []snippets.Entry) {
	copied := append([]snippets.Entry(nil), entries...)
	b.snippetCatalog.Store(&copied)
}

func (b *Bench) snippet(key, text string) (snippets.Entry, bool) {
	catalog := b.snippetCatalog.Load()
	if catalog == nil {
		return snippets.Entry{}, false
	}
	trimmed := strings.TrimSpace(text)
	for _, entry := range *catalog {
		if (key != "" && entry.Key == key) || (key == "" && trimmed != "" && strings.TrimSpace(entry.Body) == trimmed) {
			return entry, true
		}
	}
	return snippets.Entry{}, false
}

func digest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:6])
}

// RecordPrompt keeps a message delivered to a conversation in the prompt log,
// with its source. A message the client did not label, whose text is exactly
// a catalog snippet's body, is recorded as that snippet (Matched).
func (b *Bench) RecordPrompt(e *Execution, operation, text string, source work.PromptSource) {
	if b.Prompts == nil {
		return
	}
	var next []string
	if source.Kind == "" || source.Kind == work.SourceTyped || source.Kind == work.SourceSnippet {
		if entry, ok := b.snippet(source.Snippet, text); ok && (source.Kind == work.SourceSnippet || strings.TrimSpace(entry.Body) == strings.TrimSpace(text)) {
			source.Matched = source.Kind != work.SourceSnippet
			source.Kind, source.Snippet, source.Digest, next = work.SourceSnippet, entry.Key, digest(entry.Body), entry.Next
		}
	}
	_ = b.Prompts.Submit(work.Human, work.PromptPayload{Conversation: conversationOf(e), Workspace: e.CollectionID, Execution: e.ID, Text: text, Source: source, Operation: operation}, next)
}

// forgetConversation ends a deleted conversation's attempts and removes its
// prompts: deleting a conversation deletes what was said in it.
func (b *Bench) forgetConversation(ids ...string) {
	if b.Prompts != nil {
		_ = b.Prompts.Forget(ids...)
	}
}

func bytesLabel(n uint64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
