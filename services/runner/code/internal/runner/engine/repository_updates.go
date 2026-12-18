package engine

import (
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// Keep the durable operations intact until dispatch, including their individual
// origins and retry IDs. Only the provider sees the combined context. Cross at
// most one ordinary prompt and never jump an edit, steer or another workflow.
func nextDelivery(queue []agent.Operation) (agent.Operation, int) {
	first := queue[0]
	primary := 0
	typed := false
	size := 0
	count := 0
	for i, op := range queue {
		if op.Kind != agent.Message || op.QueueEditID != "" || op.HeldSteer != "" {
			break
		}
		if op.Origin == nil {
			if typed || size+len(op.Context) > 128<<10 {
				break
			}
			typed, primary = true, i
			size += len(op.Context)
		} else {
			if op.Origin.Kind != agent.OriginRepositoryAdded || op.Context != "" || size+len(op.Text)+2 > 128<<10 {
				break
			}
			size += len(op.Text) + 2
		}
		count++
	}
	if count < 2 {
		return first, 1
	}
	op := queue[primary]
	parts := []string{}
	if op.Context != "" {
		parts = append(parts, op.Context)
	}
	for i, update := range queue[:count] {
		if i != primary {
			parts = append(parts, update.Text)
		}
	}
	op.Context = strings.Join(parts, "\n\n")
	return op, count
}
