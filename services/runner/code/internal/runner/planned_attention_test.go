package runner

import (
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/engine"
	"strings"
	"testing"
	"time"
)

func TestMissionAttention(t *testing.T) {
	now := time.Now()
	obs := engine.WakeObservation{Eligible: true, QuiescentSince: now.Add(-2 * time.Minute)}
	if missionAttention("Coordinator", obs, true, now) == "" || missionAttention("Coordinator", obs, false, now) != "" {
		t.Fatal("wrong planning recovery")
	}
	for _, label := range []string{"Coordinator", "Worker"} {
		for _, reason := range []string{"auth_required", "exhausted", "pending approval or question", "stopped"} {
			if !strings.Contains(missionAttention(label, engine.WakeObservation{Reason: reason}, false, now), label) {
				t.Fatal(label, reason)
			}
		}
	}
	if missionAttention("Coordinator", engine.WakeObservation{Reason: "active turn"}, true, now) != "" {
		t.Fatal("interrupted active work")
	}
}
