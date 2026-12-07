// Package legacymissions reads the retired legacy missions (MISSIONS.md,
// "Legacy missions (retired)") for display. Nothing writes them any more:
// the logs under <State>/work/missions are read once, leniently, and folded
// into titles, tasks and plain statuses. Planned missions (internal/missionv2)
// replace everything else the legacy model did.
package legacymissions

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Task statuses, in the words the legacy board used.
const (
	Ready            = "ready"
	Blocked          = "blocked"
	Working          = "working"
	Stopped          = "stopped"
	NeedsYou         = "needs_you"
	ChangesRequested = "changes_requested"
	Done             = "done"
	Canceled         = "canceled"
)

type Mission struct {
	ID, Title, Brief, Workspace, Process string
	Created, Updated                     time.Time
	Canceled, Stopped, Deleted, Accepted bool
	CancelReason                         string
	Tasks                                []*Task
	// Ignored counts records this reader does not fold (other types, newer
	// versions, damaged lines).
	Ignored int
	// Err: the log could not be read; the mission is listed with its ID only.
	Err error
}

type Task struct {
	ID, Title, Brief, Status, Report string
	BlockedBy                        []string
	Created, Updated                 time.Time
	reported, decided, live, ended   bool
	rejected                         bool
}

// Store holds the legacy missions as they were when the Runner started.
type Store struct {
	dir      string
	missions []*Mission
	retired  bool
}

// RetiredMarker is the file whose presence records that the owner retired
// legacy missions on this installation (lazybox mission retire-legacy).
const RetiredMarker = "legacy-retired"

// Open reads every legacy mission under workDir (<State>/work). A missing
// directory is an installation that never had one.
func Open(workDir string) (*Store, error) {
	s := &Store{dir: workDir}
	if _, err := os.Stat(filepath.Join(workDir, RetiredMarker)); err == nil {
		s.retired = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(workDir, "missions"))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		id := strings.TrimSuffix(name, ".jsonl")
		m, err := Read(filepath.Join(workDir, "missions", name))
		if err == nil && m.ID != id {
			err = fmt.Errorf("log %s names mission %q", name, m.ID)
		}
		if err != nil {
			m = &Mission{ID: id, Title: id, Err: err}
		}
		s.missions = append(s.missions, m)
	}
	slices.SortFunc(s.missions, func(a, b *Mission) int { return b.Created.Compare(a.Created) })
	return s, nil
}

// Retired reports whether the owner retired legacy missions here.
func (s *Store) Retired() bool { return s.retired }

// Retire records that legacy missions are retired on this installation.
func (s *Store) Retire() error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(s.dir, RetiredMarker), []byte("frozen-v1\n"), 0o600); err != nil {
		return err
	}
	s.retired = true
	return nil
}

// Missions lists every legacy mission, newest first, deleted ones included.
func (s *Store) Missions() []*Mission { return s.missions }

// Mission returns one legacy mission.
func (s *Store) Mission(id string) (*Mission, error) {
	for _, m := range s.missions {
		if m.ID == id {
			return m, nil
		}
	}
	return nil, os.ErrNotExist
}

// Active reports a mission that was still open when legacy missions retired.
func (m *Mission) Active() bool {
	return m.Err == nil && !m.Deleted && !m.Stopped && !m.Canceled && !m.Accepted
}

type event struct {
	Seq     uint64          `json:"seq"`
	At      time.Time       `json:"at"`
	Mission string          `json:"mission"`
	Type    string          `json:"type"`
	V       int             `json:"v"`
	Payload json.RawMessage `json:"payload"`
}

type payload struct {
	Title     string   `json:"title"`
	Brief     string   `json:"brief"`
	Workspace string   `json:"workspace"`
	Preset    string   `json:"preset"`
	Task      string   `json:"task"`
	BlockedBy []string `json:"blocked_by"`
	Kind      string   `json:"kind"`
	After     string   `json:"after"`
	Reason    string   `json:"reason"`
	Summary   string   `json:"summary"`
	Gate      string   `json:"gate"`
}

// Read folds one legacy mission log.
func Read(path string) (*Mission, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	m := &Mission{}
	tasks := map[string]*Task{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for scanner.Scan() {
		var e event
		var p payload
		if json.Unmarshal(scanner.Bytes(), &e) != nil || e.V != 1 || (len(e.Payload) > 0 && json.Unmarshal(e.Payload, &p) != nil) {
			m.Ignored++
			continue
		}
		if !apply(m, tasks, e, p) {
			m.Ignored++
			continue
		}
		if e.At.After(m.Updated) {
			m.Updated = e.At
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if m.ID == "" {
		return nil, errors.New("no mission.created record")
	}
	done := map[string]bool{}
	for _, t := range m.Tasks {
		t.Status = status(t)
		done[t.ID] = t.Status == Done
	}
	for _, t := range m.Tasks {
		if t.Status == Ready && slices.ContainsFunc(t.BlockedBy, func(id string) bool { return !done[id] }) {
			t.Status = Blocked
		}
	}
	return m, nil
}

func apply(m *Mission, tasks map[string]*Task, e event, p payload) bool {
	if e.Type == "mission.created" {
		m.ID, m.Title, m.Brief, m.Workspace, m.Created = e.Mission, p.Title, p.Brief, p.Workspace, e.At
		return e.Mission != ""
	}
	if m.ID == "" {
		return false
	}
	t := tasks[p.Task]
	switch e.Type {
	case "mission.process_pinned":
		m.Process = p.Preset
	case "mission.brief_changed":
		if p.Title != "" {
			m.Title = p.Title
		}
		m.Brief = p.Brief
	case "mission.canceled":
		m.Canceled, m.CancelReason = true, p.Reason
	case "mission.stopped":
		m.Stopped = true
	case "mission.deleted":
		m.Deleted = true
	case "task.created":
		if p.Task == "" || t != nil {
			return false
		}
		t = &Task{ID: p.Task, Title: p.Title, Brief: p.Brief, BlockedBy: p.BlockedBy, Created: e.At}
		tasks[p.Task] = t
		m.Tasks = append(m.Tasks, t)
	case "task.brief_changed", "task.edge_added", "task.canceled", "task.assigned", "attempt.started", "attempt.ended", "task.reported", "gate.requested", "gate.passed", "gate.rejected":
		if t == nil {
			return false
		}
		switch e.Type {
		case "task.brief_changed":
			if p.Title != "" {
				t.Title = p.Title
			}
			t.Brief = p.Brief
		case "task.edge_added":
			if p.Kind == "blocked_by" && p.After != "" {
				t.BlockedBy = append(t.BlockedBy, p.After)
			}
		case "task.canceled":
			t.Status = Canceled
		case "task.assigned", "attempt.started":
			t.live, t.ended, t.reported, t.decided, t.rejected = true, false, false, false, false
		case "attempt.ended":
			t.ended = true
		case "task.reported":
			t.reported, t.decided, t.Report = true, false, p.Summary
		case "gate.passed":
			t.decided, t.rejected = true, false
			if p.Gate == "accepted" && m.Process == "issue-to-pr" {
				m.Accepted = true
			}
		case "gate.rejected":
			t.decided, t.rejected, t.reported = true, true, false
		}
		t.Updated = e.At
	default:
		return false
	}
	return true
}

func status(t *Task) string {
	switch {
	case t.Status == Canceled:
		return Canceled
	case t.decided && !t.rejected:
		return Done
	case t.rejected:
		return ChangesRequested
	case t.reported:
		return NeedsYou
	case t.live && !t.ended:
		return Working
	case t.live && t.ended:
		return Stopped
	}
	return Ready
}
