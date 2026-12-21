package runner

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/items"
)

// Only a new owner operation starts a new allowance. Runner wake messages
// and revisions to the list cannot refresh the budget.
func latestRequest(e *Execution, n uint64) uint64 {
	for n > 0 {
		start := n - min(n, 64)
		rows, err := e.spool.Range(start, n)
		if err != nil {
			return 0
		}
		for i := len(rows) - 1; i >= 0; i-- {
			var ev struct {
				Type, Kind string
				Data       struct{ Origin *agent.Origin }
			}
			if json.Unmarshal(rows[i].Value, &ev) != nil {
				return 0
			}
			if ev.Type == "operation_accepted" && ev.Data.Origin == nil && (ev.Kind == "message" || ev.Kind == "steer") {
				return start + uint64(i) + 1
			}
		}
		n = start
	}
	return 0
}

func (p *followPlan) evaluate(rows []artifacts.TodoRow, check func(artifacts.TodoRow, []string) pullResult) {
	byID := make(map[string]artifacts.TodoRow, len(rows))
	complete := map[string]bool{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	var investigate string
	var blockers []string
	var visit func(string) bool
	visit = func(id string) bool {
		if done, ok := complete[id]; ok {
			return done
		}
		row := byID[id]
		complete[id] = false
		for _, dep := range row.DependsOn {
			if !visit(dep) {
				return false
			}
		}
		text := strings.TrimSpace(row.Text)
		switch {
		case row.Owner == "you" || strings.HasPrefix(strings.ToLower(text), "you:"):
			if row.Status != "done" {
				p.wait = text
				return false
			}
		case followPR.MatchString(text):
			result := check(row, followPR.FindStringSubmatch(text))
			if result.wait != "" {
				p.wait = result.wait + " · " + text
				if result.gap {
					p.gap = p.wait
				}
				return false
			}
			if result.action != "" {
				if p.action == "" {
					p.action = result.action + " · " + text
				}
				return false
			}
			p.verified = append(p.verified, text)
			p.evidence = append(p.evidence, "verified:"+text)
		case row.Status != "done":
			if blocker := strings.TrimSpace(row.BlockedBy); blocker != "" {
				blockers = append(blockers, row.ID)
				if slices.Contains(p.reviewedBlockers, row.ID) && strings.TrimSpace(row.Evidence) != "" {
					p.wait = blocker
				} else if investigate == "" {
					investigate = "Investigate blocker · " + text
				}
			} else if p.action == "" {
				p.action = text
			}
			return false
		}
		complete[id] = true
		p.done++
		return true
	}
	for _, row := range rows {
		visit(row.ID)
	}
	// Once independent work is exhausted, ask for a second look at all
	// reported blockers. Waiting requires both that review and evidence.
	if p.action == "" && investigate != "" {
		p.blockers = blockers
		p.action = investigate
	}
}

func (b *Bench) hasDelivered(ws, key string) bool {
	for _, l := range b.WorkItems().Links(items.Filter{Workspace: ws, Live: true}) {
		if l.Role == items.RoleDelivers && l.Ref.Provider == "github" && strings.EqualFold(l.Ref.Key, key) {
			return true
		}
	}
	return false
}
