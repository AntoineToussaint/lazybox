package runner

import (
	"errors"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/rotation"
)

func (b *Bench) taskPolicy(e *Execution, provider string) *rotation.TaskPolicy {
	if agent.TypeOf(e.Purpose).Name != agent.Coding || (provider != "codex" && provider != "claude") {
		return nil
	}
	return &rotation.TaskPolicy{
		Mode: b.Preferences.StructuredMemory, Select: selectTask, Infer: inferTask, Limit: maxTaskSlots,
		Refresh: func(open *agent.Open) error {
			e.activity.Lock()
			base, size, options := e.Saved.Context, e.Saved.BriefingBytes, e.Options
			e.activity.Unlock()
			if size <= 0 || size > len(base) {
				return errors.New("start a new conversation to switch tasks with current instructions")
			}
			sections := b.briefingSections(provider, e.Purpose, e.CollectionID, e.browserTools)
			open.Context = base[:len(base)-size] + sharedBriefing(sections, options, agent.TypeOf(e.Purpose).Workspace)
			open.Workflow = options.Workflow
			return nil
		},
		Ready: func() bool {
			for _, c := range b.Commands.List(e.ID) {
				if !c.Done {
					return false
				}
			}
			return true
		},
	}
}

// Only an explicit first line may create a session. Ordinary text can
// select an existing one but cannot manufacture a provider reference.
func selectTask(op agent.Operation, names []string) (string, error) {
	first, _, _ := strings.Cut(strings.TrimSpace(op.Text), "\n")
	if len(first) >= 5 && strings.EqualFold(first[:5], "task:") {
		name := strings.ToLower(strings.TrimSpace(first[5:]))
		if len(name) > 96 || len(taskTerms(name)) == 0 || secretLike.MatchString(name) || strings.ContainsAny(name, "\r\x00") {
			return "", errors.New("give the task a descriptive name up to 96 bytes without sensitive identifiers")
		}
		return name, nil
	}
	text := taskRequest(op)
	if text == "" || len(names) < 2 {
		return "", nil
	}
	// Be more conservative than excerpt recall. Only a return cue may
	// switch writers, so merely discussing another task stays here.
	target, ok := strings.CutPrefix(strings.ToLower(text), "back to ")
	if !ok {
		return "", nil
	}
	// Instructions can mention another task or a high-scoring file path.
	// Only the requested name can authorize a writer switch.
	if i := strings.IndexAny(target, ",:;\n"); i >= 0 {
		target = target[:i]
	}
	target = strings.TrimSpace(target)
	for _, name := range names {
		if target == name {
			return name, nil
		}
	}
	return "", nil
}

// actionSubject strips a leading instruction, which is a weak signal
// for matching topics (e.g. two unrelated "inspect" requests).
func actionSubject(text string) (string, bool) {
	verb, subject, _ := strings.Cut(strings.TrimPrefix(text, "please "), " ")
	switch verb {
	case "investigate", "inspect", "debug", "fix", "update", "implement", "review", "refactor", "explain":
		return subject, true
	}
	return text, false
}

// inferTask accepts a short independent instruction. Reuse only an exact
// subject. Partial overlap, references and compound requests stay put.
func inferTask(op agent.Operation, names []string) string {
	text := strings.ToLower(taskRequest(op))
	if strings.ContainsAny(text, "\r\n") || op.Context != "" {
		return ""
	}
	subject, action := actionSubject(text)
	if !action {
		// A question can return to a known subject, never create a new
		// history. Match the whole subject to avoid incidental mentions.
		if !strings.HasSuffix(text, "?") {
			return ""
		}
		question := strings.TrimSuffix(text, "?")
		for _, prefix := range []string{"how does ", "what is ", "what about ", "which tests cover ", "what tests cover ", "where is "} {
			if target, ok := strings.CutPrefix(question, prefix); ok {
				if prefix == "how does " {
					target = strings.TrimSuffix(target, " work")
				}
				for _, name := range names {
					if target == name && len(taskTerms(name)) >= 2 {
						return name
					}
				}
			}
		}
		return ""
	}
	subject = strings.TrimSpace(strings.TrimSuffix(subject, "."))
	subject = strings.TrimPrefix(subject, "the ")
	if len(subject) > 96 || strings.ContainsAny(subject, ",;:?!") || secretLike.MatchString(subject) {
		return ""
	}
	// A phrase such as "colors in the sidebar" can identify a known
	// two-word name. Never invent a label from this transformation.
	words := strings.Fields(subject)
	if (len(words) == 3 || (len(words) == 4 && words[2] == "the")) && (words[1] == "in" || words[1] == "of") {
		candidate := words[len(words)-1] + " " + words[0]
		if len(taskTerms(candidate)) != 2 {
			return ""
		}
		for _, name := range names {
			if name == subject {
				return name
			}
		}
		for _, name := range names {
			if name == candidate {
				return name
			}
		}
		return ""
	}
	if len(words) < 2 || len(words) > 5 || len(taskTerms(subject)) != len(words) {
		return ""
	}
	for _, word := range words {
		if taskWord.FindString(word) != word {
			return ""
		}
		switch word {
		case "its", "those", "these", "same", "previous", "other", "related", "above", "below", "remaining", "both", "instead", "them", "without", "against", "versus", "after", "before":
			return ""
		}
	}
	subject = strings.Join(words, " ")
	overlap := false
	for _, name := range names {
		if name == subject {
			return name
		}
		terms := taskTerms(name)
		for _, word := range words {
			if terms[word] {
				overlap = true
			}
		}
	}
	if overlap {
		return ""
	}
	return subject
}
