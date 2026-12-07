package legacymissions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The fixtures are real legacy logs (they were the retired fold's golden
// files). Statuses match that board except where it relied on live
// observation a frozen reader does not have: an attempt that ended without a
// report is "stopped" (the board said "failed" when its conversation was
// gone), and an attempt that never ended is "working" (the board said
// "needs_you" when its agent waited for input).
func TestFixtureStatuses(t *testing.T) {
	want := map[string]string{
		"claimed-without-evidence": "t_1=needs_you t_2=ready",
		"failed-and-unknown":       "t_gone=stopped t_cancel=canceled t_ci=working",
		"observed-run":             "t_parse=needs_you t_docs=blocked t_bench=working",
		"verified-accepted":        "t_ok=done t_stale=needs_you t_redo=changes_requested t_ask=working",
	}
	for name, statuses := range want {
		m, err := Read(filepath.Join("testdata", "missions", name+".jsonl"))
		if err != nil {
			t.Fatal(name, err)
		}
		var got []string
		for _, task := range m.Tasks {
			got = append(got, task.ID+"="+task.Status)
		}
		if strings.Join(got, " ") != statuses {
			t.Errorf("%s: %s, want %s", name, strings.Join(got, " "), statuses)
		}
		if m.Title == "" || m.Created.IsZero() {
			t.Errorf("%s: missing title or creation: %+v", name, m)
		}
	}
}

// A damaged or foreign log is listed with its error, never hides the others,
// and the retired marker is read and written in the work directory.
func TestOpenListsDamagedLogsAndTheRetiredMarker(t *testing.T) {
	dir := t.TempDir()
	missions := filepath.Join(dir, "missions")
	if err := os.MkdirAll(missions, 0o700); err != nil {
		t.Fatal(err)
	}
	good, err := os.ReadFile(filepath.Join("testdata", "missions", "observed-run.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := Read(filepath.Join("testdata", "missions", "observed-run.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{m.ID + ".jsonl": string(good), "broken.jsonl": "not json\n", "other.jsonl": string(good)} {
		if err = os.WriteFile(filepath.Join(missions, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Missions()) != 3 || s.Retired() {
		t.Fatalf("missions %d, retired %v", len(s.Missions()), s.Retired())
	}
	if got, err := s.Mission(m.ID); err != nil || got.Err != nil || len(got.Tasks) != 3 || !got.Active() {
		t.Fatalf("readable mission: %+v %v", got, err)
	}
	for _, id := range []string{"broken", "other"} {
		if got, err := s.Mission(id); err != nil || got.Err == nil || got.Active() {
			t.Fatalf("%s should be listed with its error: %+v %v", id, got, err)
		}
	}
	if err = s.Retire(); err != nil {
		t.Fatal(err)
	}
	if again, err := Open(dir); err != nil || !again.Retired() {
		t.Fatalf("retired marker not kept: %v", err)
	}
	if empty, err := Open(filepath.Join(dir, "absent")); err != nil || len(empty.Missions()) != 0 {
		t.Fatalf("an installation without legacy missions: %v", err)
	}
}
