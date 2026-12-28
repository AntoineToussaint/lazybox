package runner

import (
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/journal"
)

// A lesson review runs at the reviewed work's permission, except read-only:
// a review that cannot write cannot publish its report.
func TestLessonPermissionCarriesOverTheWorksWritablePermission(t *testing.T) {
	for source, want := range map[string]string{"": "", "inherit": "inherit", "ask": "ask", "yolo": "yolo", "read-only": ""} {
		if got := lessonPermission(source); got != want {
			t.Errorf("lessonPermission(%q) = %q, want %q", source, got, want)
		}
	}
}

func TestLessonExcerptsKeepDistinctSpeakersAndTurns(t *testing.T) {
	records := []journal.Record{
		{Sequence: 1, Value: []byte(`{"type":"message_delta","text":"**Lesson "}`)},
		{Sequence: 2, Value: []byte(`{"type":"message_delta","text":"learned** Reset first."}`)},
		{Sequence: 3, Value: []byte(`{"type":"message_delta","agentId":"child","text":"Other agent"}`)},
		{Sequence: 4, Value: []byte(`{"type":"message_delta","agentId":"child","turnId":"next","text":"Next turn"}`)},
		{Sequence: 6, Value: []byte(`{"type":"message_delta","agentId":"child","turnId":"next","text":"After gap"}`)},
	}
	got, person := recentWorkflowExcerpts(records, 1024, true)
	if got != "agent [1]: **Lesson learned** Reset first.\nagent [3]: Other agent\nagent [4]: Next turn\nagent [6]: After gap\n" || person != "" {
		t.Fatalf("unexpected review evidence %q, user text %q", got, person)
	}
}
