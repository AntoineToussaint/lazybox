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
		Mode: b.Preferences.StructuredMemory, Select: selectTask, Limit: maxTaskSlots,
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
	if !strings.HasPrefix(strings.ToLower(text), "back to ") {
		return "", nil
	}
	var index taskMemory
	for _, name := range names {
		index.slots = append(index.slots, taskSlot{terms: taskTerms(name)})
	}
	if i := index.match(taskTerms(text)); i >= 0 {
		return names[i], nil
	}
	return "", nil
}
