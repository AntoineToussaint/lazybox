package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/processguard"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/journal"
)

// evidence is everything a client can read of a command.
type evidence struct {
	Status  Status
	Output  []byte
	Records []journal.Record
}

func evidenceOf(t *testing.T, c *Command) evidence {
	t.Helper()
	e := evidence{Status: c.Status()}
	for offset := uint64(0); offset < e.Status.Offset; {
		data, _, err := c.Read(testContext(t), offset, 64<<10)
		if err != nil || len(data) == 0 {
			t.Fatalf("read %s at %d: %d bytes, %v", e.Status.ID, offset, len(data), err)
		}
		e.Output = append(e.Output, data...)
		offset += uint64(len(data))
	}
	for cursor := uint64(0); ; {
		r, err := c.Next(testContext(t), cursor)
		if err == io.EOF || (err != nil && e.Status.Error != "" && err.Error() == e.Status.Error) {
			break
		}
		if err != nil {
			t.Fatalf("next %s after %d: %v", e.Status.ID, cursor, err)
		}
		e.Records = append(e.Records, r)
		cursor = r.Sequence
	}
	return e
}

func sorted(states []Status) []Status {
	slices.SortFunc(states, func(a, b Status) int { return strings.Compare(a.ID, b.ID) })
	return states
}

// A Runner that restarts with many finished commands reads how each ended,
// not its output, and holds none of their journals open: starting costs the
// same whatever they printed. Reading one afterwards gives exactly what it
// gave before the restart.
func TestARestartReadsOnlyTheEndsOfFinishedCommands(t *testing.T) {
	const count, chunk = 200, 32 << 10
	dir := t.TempDir()
	m, err := New(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	// Real pipes with real output, finished the ways a pipe finishes.
	var wg sync.WaitGroup
	for worker := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data := bytes.Repeat([]byte{byte('a' + worker)}, chunk)
			for i := range count / 8 {
				c, err := m.Register(Spec{SessionID: fmt.Sprint("session-", worker), Title: fmt.Sprint("build ", i)})
				if err != nil {
					t.Error(err)
					return
				}
				if err = c.Publish(0, data); err != nil {
					t.Error(err)
					return
				}
				switch i % 3 {
				case 0:
					err = c.FinishPipe(nil)
				case 1:
					err = c.FinishPipeWith(nil, &Report{ExitCode: i, OutputBytes: chunk, AgentBytes: 120, Filter: "go-test", AgentView: "FAIL pkg"})
				default:
					err = c.FinishPipeSignalled(errors.New("stopped"), "terminated", nil)
				}
				if err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	if t.Failed() {
		t.FailNow()
	}
	listed := sorted(m.List(""))
	if len(listed) != count {
		t.Fatalf("%d commands, want %d", len(listed), count)
	}
	// Every command's status is compared, and all that can be read of one in
	// eight: reading them all is most of what this test would cost.
	before := map[string]evidence{}
	var total int64
	for i, state := range listed {
		c, err := m.Get(state.ID)
		if err != nil {
			t.Fatal(err)
		}
		if i%8 == 0 {
			before[state.ID] = evidenceOf(t, c)
		}
		info, err := os.Stat(filepath.Join(dir, state.ID+".jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		total += info.Size()
	}
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}

	openBefore, readBefore := journal.Usage()
	reopened, err := New(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	const kept = 8
	reopened.spools.keep = kept
	openAfter, readAfter := journal.Usage()
	if openAfter != openBefore {
		t.Fatalf("a Runner that restarted holds %d journals of finished commands open", openAfter-openBefore)
	}
	// Two small reads a journal (its last record and its first), far less
	// than the output each holds.
	if read, bound := readAfter-readBefore, int64(count*2*4096); read > bound || bound*4 > total {
		t.Fatalf("a restart read %d bytes of %d finished commands holding %d (bound %d)", read, count, total, bound)
	}
	if after := sorted(reopened.List("")); !reflect.DeepEqual(after, listed) {
		t.Fatal("the commands listed changed across the restart")
	}
	for id, want := range before {
		c, err := reopened.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if got := evidenceOf(t, c); !reflect.DeepEqual(got, want) {
			t.Fatalf("command %s reads differently after the restart:\n%+v\nwant\n%+v", id, got.Status, want.Status)
		}
	}
	// More commands than may stay open were just read: only the last few are.
	if open, _ := journal.Usage(); len(before) <= kept || open-openBefore != kept {
		t.Fatalf("%d journals stay open after reading %d commands, want %d", open-openBefore, len(before), kept)
	}
	if err = reopened.Close(); err != nil {
		t.Fatal(err)
	}
	if open, _ := journal.Usage(); open != openBefore {
		t.Fatalf("a closed Manager holds %d journals open", open-openBefore)
	}
}

// replayOf is what replaying the whole journal at path says of its command.
func replayOf(t *testing.T, path string) replay {
	t.Helper()
	var r replay
	j, err := journal.OpenExisting(path, 8<<20, journal.Each(r.apply))
	if err != nil {
		t.Fatal(err)
	}
	_ = j.Dispose()
	return r
}

// record writes a command's journal as a previous Runner would have left it.
func record(t *testing.T, dir, id string, outputs ...Output) string {
	t.Helper()
	path := filepath.Join(dir, id+".jsonl")
	j, err := journal.Open(path, 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	for _, output := range outputs {
		if _, err = j.Append(output); err != nil {
			t.Fatal(err)
		}
	}
	if err = j.Dispose(); err != nil {
		t.Fatal(err)
	}
	return path
}

// The ends of a journal say a command finished only when replaying all of it
// would say the same, with the same status and host; anything else is left to
// the replay.
func TestTheEndsOfAJournalAgreeWithItsReplayOrDefer(t *testing.T) {
	dir := t.TempDir()
	exit := 3
	running := Status{ID: "hosted", Mode: "managed", Spec: Spec{SessionID: "s", Title: "serve", Argv: []string{"serve"}}, StartedAt: 7}
	done := running
	done.Done, done.ExitCode, done.Offset = true, &exit, 5
	unconfirmed := done
	unconfirmed.ID, unconfirmed.ExitCode, unconfirmed.Error = "unconfirmed", nil, processguard.ErrCleanupUnconfirmed.Error()
	followed := Status{ID: "followed", Mode: "pipe", Following: true, Spec: Spec{SessionID: "s"}}
	stopped := followed
	stopped.Done, stopped.Signal = true, "terminated"

	finished := map[string]string{
		"hosted": record(t, dir, "hosted",
			Output{Type: "registered", Status: &running, Host: "host-1"},
			Output{Type: "output", Channel: "stdout", Data: []byte("hello"), Seq: 1},
			Output{Type: "completed", Offset: 5, Status: &done}),
		"unconfirmed": record(t, dir, "unconfirmed",
			Output{Type: "registered", Status: &Status{ID: "unconfirmed", Mode: "managed", Spec: running.Spec, StartedAt: 7}, Host: "host-2"},
			Output{Type: "output", Channel: "stdout", Data: []byte("hello"), Seq: 1},
			Output{Type: "completed", Offset: 5, Status: &unconfirmed}),
		// A stop asked as the run completed is recorded just after it.
		"followed": record(t, dir, "followed",
			Output{Type: "registered", Status: &Status{ID: "followed", Mode: "pipe", Spec: followed.Spec}},
			Output{Type: "status", Status: &followed},
			Output{Type: "request", Request: requestBackground},
			Output{Type: "completed", Status: &stopped},
			Output{Type: "request", Request: requestStop}),
	}
	for id, path := range finished {
		state, host, ok := finishedFromEnds(path)
		want := replayOf(t, path)
		if !ok || !reflect.DeepEqual(state, want.state) || host != want.host || state.ID != id {
			t.Fatalf("%s: ends say %+v on %q (%v), its replay %+v on %q", id, state, host, ok, want.state, want.host)
		}
	}

	deferred := map[string]string{
		"still running": record(t, dir, "running",
			Output{Type: "registered", Status: &running, Host: "host-3"},
			Output{Type: "output", Channel: "stdout", Data: []byte("hello"), Seq: 1}),
		"asked to stop, not stopped": record(t, dir, "asked",
			Output{Type: "registered", Status: &Status{ID: "asked", Mode: "pipe", Spec: followed.Spec}},
			Output{Type: "status", Status: &followed},
			Output{Type: "request", Request: requestStop}),
		"output after a completion": record(t, dir, "after",
			Output{Type: "registered", Status: &running},
			Output{Type: "completed", Status: &done},
			Output{Type: "output", Channel: "stdout", Data: []byte("late")}),
		"no registration": record(t, dir, "headless",
			Output{Type: "output", Channel: "stdout", Data: []byte("hello")},
			Output{Type: "completed", Status: &done}),
	}
	torn := record(t, dir, "torn", Output{Type: "registered", Status: &running}, Output{Type: "completed", Status: &done})
	data, err := os.ReadFile(torn)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(torn, data[:len(data)-2], 0600); err != nil {
		t.Fatal(err)
	}
	deferred["a completion never finished writing"] = torn
	for name, path := range deferred {
		if state, _, ok := finishedFromEnds(path); ok {
			t.Fatalf("%s: read as finished from its ends: %+v", name, state)
		}
	}

	// The Manager gives the same commands: the finished ones with their host,
	// the one whose stop is unconfirmed still holding its slot.
	for _, name := range []string{"running", "asked", "after", "headless", "torn"} {
		if err = journal.Remove(filepath.Join(dir, name+".jsonl")); err != nil {
			t.Fatal(err)
		}
	}
	m, err := NewHosted(dir, 8<<20, 0, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if _, host := m.HostOf("unconfirmed"); host != "host-2" {
		t.Fatalf("an unconfirmed command lost the host to check: %q", host)
	}
	c, err := m.Get("unconfirmed")
	if err != nil || !c.Status().CleanupUnconfirmed() {
		t.Fatalf("unconfirmed cleanup lost across the restart: %v", err)
	}
	if c, err = m.Get("hosted"); err != nil || string(evidenceOf(t, c).Output) != "hello" || *c.Status().ExitCode != 3 {
		t.Fatalf("a finished hosted command reads differently: %v", err)
	}
	if err = m.Settle("unconfirmed", "checked: stopped"); err != nil {
		t.Fatal(err)
	}
	_ = m.Close()
	if m, err = NewHosted(dir, 8<<20, 0, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if c, err = m.Get("unconfirmed"); err != nil || c.Status().Error != "checked: stopped" {
		t.Fatalf("a settled command is unsettled after a restart: %v", err)
	}
}

// A finished command's damaged journal faults the read of that command. It
// used to keep the Runner from starting, and every other command with it.
func TestADamagedFinishedJournalFaultsItsReadsNotTheRunner(t *testing.T) {
	dir := t.TempDir()
	m, err := New(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for range 2 {
		c, err := m.Register(Spec{SessionID: "s", Title: "build"})
		if err != nil {
			t.Fatal(err)
		}
		for offset, part := range []string{"one", "two", "three"} {
			if err = c.Publish(uint64(len(strings.Join([]string{"one", "two", "three"}[:offset], ""))), []byte(part)); err != nil {
				t.Fatal(err)
			}
		}
		if err = c.FinishPipe(nil); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, c.Status().ID)
	}
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ids[0]+".jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(data, []byte{'\n'})
	lines[2] = []byte("not a record\n")
	if err = os.WriteFile(path, bytes.Join(lines, nil), 0600); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(dir, 1<<20)
	if err != nil {
		t.Fatal("a damaged finished journal kept the Runner from starting:", err)
	}
	defer reopened.Close()
	damaged, err := reopened.Get(ids[0])
	if err != nil || !damaged.Status().Done || damaged.Status().Offset != 11 {
		t.Fatalf("the damaged command's status: %+v %v", damaged.Status(), err)
	}
	if _, _, err = damaged.Read(testContext(t), 0, 64); err == nil || !strings.Contains(err.Error(), "corrupt journal") {
		t.Fatal("reading a damaged journal:", err)
	}
	if _, err = damaged.Next(testContext(t), 0); err == nil || !strings.Contains(err.Error(), "corrupt journal") {
		t.Fatal("following a damaged journal:", err)
	}
	if tail := damaged.Tail(testContext(t), 64); len(tail) != 0 {
		t.Fatalf("the tail of a damaged journal: %q", tail)
	}
	intact, err := reopened.Get(ids[1])
	if err != nil || string(evidenceOf(t, intact).Output) != "onetwothree" {
		t.Fatalf("the command beside a damaged one: %v", err)
	}
}

// The length of an output's data is read from its text, as decoding it gives.
func TestReplayReadsOutputLengthsWithoutDecodingThem(t *testing.T) {
	for _, size := range []int{0, 1, 2, 3, 4, 5, 32 << 10} {
		line, err := json.Marshal(Output{Type: "output", Offset: 10, Data: bytes.Repeat([]byte{0xfb}, size), Seq: 4})
		if err != nil {
			t.Fatal(err)
		}
		var r replay
		if err = r.apply(journal.Record{Value: line}); err != nil || r.state.Offset != 10+uint64(size) || r.seq != 4 {
			t.Fatalf("%d bytes of output replayed to offset %d, seq %d: %v", size, r.state.Offset, r.seq, err)
		}
	}
	var r replay
	if err := r.apply(journal.Record{Value: []byte(`{"type":"output","offset":1,"data":"\/\/8="}`)}); err != nil || r.state.Offset != 3 {
		t.Fatalf("escaped data replayed to offset %d: %v", r.state.Offset, err)
	}
}

// writeFinished writes the journal of a finished command with size bytes of
// output directly, as a Runner would have recorded it.
func writeFinished(tb testing.TB, dir string, n, size int, chunk []byte) {
	tb.Helper()
	id := fmt.Sprintf("command-%05d", n)
	state := Status{ID: id, Mode: "managed", StartedAt: 1, Spec: Spec{SessionID: fmt.Sprint("session-", n%50), Title: "make check", Cwd: "/work", Argv: []string{"make", "check"}}}
	var file bytes.Buffer
	sequence := uint64(0)
	add := func(output Output) {
		value, err := json.Marshal(output)
		if err != nil {
			tb.Fatal(err)
		}
		sequence++
		line, err := json.Marshal(journal.Record{Sequence: sequence, Time: time.Unix(1_700_000_000, 0).UTC(), Value: value})
		if err != nil {
			tb.Fatal(err)
		}
		file.Write(line)
		file.WriteByte('\n')
	}
	add(Output{Type: "registered", Status: &state, Host: "host-" + id})
	for ; size > 0; size -= len(chunk) {
		data := chunk[:min(size, len(chunk))]
		add(Output{Type: "output", Channel: "stdout", Offset: state.Offset, Data: data, Seq: sequence})
		state.Offset += uint64(len(data))
	}
	exit := 0
	state.Done, state.ExitCode = true, &exit
	add(Output{Type: "completed", Offset: state.Offset, Status: &state})
	if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), file.Bytes(), 0600); err != nil {
		tb.Fatal(err)
	}
}

// BenchmarkOpenTenThousandFinishedCommands opens a Manager on the commands a
// long-lived Runner accumulates, sized like a real one's: most under 4 KB,
// one in sixteen between 64 KB and 1 MB, ten at the 8 MiB budget.
func BenchmarkOpenTenThousandFinishedCommands(b *testing.B) {
	const budget = 8 << 20
	dir := b.TempDir()
	chunk := bytes.Repeat([]byte("ok  \tgithub.com/example/pkg\t0.412s\n"), 32<<10/36)
	sizes := rand.New(rand.NewPCG(1, 2))
	var total int64
	for n := range 10_000 {
		size := sizes.IntN(2800)
		switch {
		case n%1000 == 999:
			size = budget * 72 / 100 // base64 and framing fill the budget
		case n%16 == 7:
			size = 48<<10 + sizes.IntN(700<<10)
		}
		writeFinished(b, dir, n, size, chunk)
		total += int64(size)
	}
	b.ResetTimer()
	var opening time.Duration
	for range b.N {
		start := time.Now()
		m, err := NewHostedOn(dir, budget, 0, "", nil)
		if err != nil {
			b.Fatal(err)
		}
		opening += time.Since(start)
		if len(m.items) != 10_000 {
			b.Fatal(len(m.items))
		}
		if err = m.Detach(); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(total)/(1<<20), "output-MiB")
	b.ReportMetric(float64(opening.Milliseconds())/float64(b.N), "open-ms/op")
}
