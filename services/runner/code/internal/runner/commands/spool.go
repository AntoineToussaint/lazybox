package commands

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"sync"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/journal"
)

// spool is a command's journal. A running command holds it open for writing.
// A finished one holds no file: its journal is opened read-only when someone
// reads it, and closed again once nobody does and newer reads have pushed it
// out of the few the Manager keeps open (spoolPool). A Runner that knows ten
// thousand finished commands then holds a handful of their files, not all.
//
// A finished command's journal is therefore first read in full when it is
// first read, not when the Runner starts. One that is damaged, or larger than
// the Runner's command budget, fails that read (Next, Read) and only that
// command; it does not keep the Runner from starting.
type spool struct {
	pool  *spoolPool
	path  string
	limit int64

	mu sync.Mutex
	// journal is nil while a finished command's file is not open.
	journal *journal.Journal
	// live: the command still writes to it; it is never closed for being idle.
	live bool
	// users are the reads in progress: the file stays open under them.
	users int
}

// spoolPool keeps the journals of finished commands that were read last open,
// so a reader that takes one record at a time does not open the journal for
// each. It is bounded: the least recently read one is closed first.
type spoolPool struct {
	mu     sync.Mutex
	keep   int
	idle   []*spool // open and unread, least recently read first
	closed bool
}

// keepOpen is how many finished commands' journals stay open between reads.
const keepOpen = 32

// finishedSpool is the journal at path of a command that no longer writes.
func (p *spoolPool) finishedSpool(path string, limit int64) *spool {
	return &spool{pool: p, path: path, limit: limit}
}

// liveSpool is a journal open for writing.
func (p *spoolPool) liveSpool(path string, limit int64, j *journal.Journal) *spool {
	return &spool{pool: p, path: path, limit: limit, journal: j, live: true}
}

// reading returns the journal for one read, opening a finished command's if
// it is not open; done ends the read. The journal stays open until then.
func (s *spool) reading() (j *journal.Journal, done func(), err error) {
	s.mu.Lock()
	if s.journal == nil {
		if s.journal, err = journal.OpenExisting(s.path, s.limit); err != nil {
			s.mu.Unlock()
			return nil, nil, err
		}
	}
	s.users++
	j = s.journal
	s.mu.Unlock()
	s.pool.take(s)
	return j, func() {
		s.mu.Lock()
		s.users--
		park := s.users == 0 && !s.live
		s.mu.Unlock()
		if park {
			s.pool.park(s)
		}
	}, nil
}

// writing is the journal while the command may still write to it.
func (s *spool) writing() (*journal.Journal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.live {
		return nil, os.ErrClosed
	}
	return s.journal, nil
}

func (s *spool) Append(value any) (journal.Record, error) {
	j, err := s.writing()
	if err != nil {
		return journal.Record{}, err
	}
	return j.Append(value)
}

func (s *spool) AppendReserved(value any) (journal.Record, error) {
	j, err := s.writing()
	if err != nil {
		return journal.Record{}, err
	}
	return j.AppendReserved(value)
}

// Count is how many records the journal holds; zero for one that cannot be
// read.
func (s *spool) Count() uint64 {
	j, done, err := s.reading()
	if err != nil {
		return 0
	}
	defer done()
	return j.Count()
}

// Close ends writing: nothing more is appended, waiting readers see the end,
// and the file is closed once they have read it and it is idle.
func (s *spool) Close() error {
	s.mu.Lock()
	if !s.live {
		s.mu.Unlock()
		return nil
	}
	s.live = false
	err := s.journal.Close()
	park := s.users == 0
	s.mu.Unlock()
	if park {
		s.pool.park(s)
	}
	return err
}

// Dispose closes the file now: for a journal nobody reads yet.
func (s *spool) Dispose() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.live = false
	if s.journal == nil {
		return nil
	}
	j := s.journal
	s.journal = nil
	return j.Dispose()
}

// take removes a spool that is read again from those waiting to be closed.
func (p *spoolPool) take(s *spool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.removeLocked(s)
}

func (p *spoolPool) removeLocked(s *spool) {
	for i, idle := range p.idle {
		if idle == s {
			p.idle = append(p.idle[:i], p.idle[i+1:]...)
			return
		}
	}
}

// park keeps an unread finished journal open as the most recently read, and
// closes those past the bound.
func (p *spoolPool) park(s *spool) {
	p.mu.Lock()
	p.removeLocked(s)
	p.idle = append(p.idle, s)
	keep := p.keep
	if p.closed {
		keep = 0
	}
	var evicted []*spool
	if over := len(p.idle) - keep; over > 0 {
		evicted = append(evicted, p.idle[:over]...)
		p.idle = append([]*spool(nil), p.idle[over:]...)
	}
	p.mu.Unlock()
	for _, e := range evicted {
		e.closeIdle()
	}
}

// closeIdle closes the file unless a read began meanwhile: that read parks
// the spool again when it ends.
func (s *spool) closeIdle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.users > 0 || s.live || s.journal == nil {
		return
	}
	_ = s.journal.Dispose()
	s.journal = nil
}

// close closes every idle journal, and from then on each as its read ends:
// a Manager that shut down keeps no file open.
func (p *spoolPool) close() {
	p.mu.Lock()
	p.closed = true
	idle := p.idle
	p.idle = nil
	p.mu.Unlock()
	for _, s := range idle {
		s.closeIdle()
	}
}

// replayed is a journal record as a restart reads it: everything of an Output
// but its data, of which only the length matters.
type replayed struct {
	Type    string     `json:"type"`
	Offset  uint64     `json:"offset"`
	Data    dataLength `json:"data"`
	Status  *Status    `json:"status"`
	Host    string     `json:"host"`
	Seq     uint64     `json:"seq"`
	Request string     `json:"request"`
}

// dataLength is the length of an Output's data, read from its base64 text
// without decoding it.
type dataLength uint64

func (n *dataLength) UnmarshalJSON(b []byte) error {
	if len(b) < 2 || b[0] != '"' {
		*n = 0 // null
		return nil
	}
	text := b[1 : len(b)-1]
	for _, c := range text {
		if c == '\\' {
			// Escaped by another writer: decode it as the reader would.
			var data []byte
			if err := json.Unmarshal(b, &data); err != nil {
				return err
			}
			*n = dataLength(len(data))
			return nil
		}
	}
	length := base64.StdEncoding.DecodedLen(len(text))
	for i := len(text); i > 0 && text[i-1] == '='; i-- {
		length--
	}
	*n = dataLength(length)
	return nil
}

// replay is what a command's journal says of it, record by record.
type replay struct {
	state                              Status
	host                               string
	seq                                uint64
	stopRequested, backgroundRequested bool
}

func (r *replay) apply(record journal.Record) error {
	var output replayed
	if err := json.Unmarshal(record.Value, &output); err != nil {
		return err
	}
	if output.Status != nil {
		r.state = *output.Status
	}
	if output.Host != "" {
		r.host = output.Host
	}
	if output.Type == "output" {
		r.state.Offset = output.Offset + uint64(output.Data)
		r.seq = max(r.seq, output.Seq)
	}
	if output.Type == "request" {
		r.stopRequested = r.stopRequested || output.Request == requestStop
		r.backgroundRequested = r.backgroundRequested || output.Request == requestBackground
	}
	if output.Status != nil && output.Status.Background {
		r.backgroundRequested = false // The run moved: asked and answered.
	}
	return nil
}

// endsBudget bounds what a restart reads of each end of a journal to learn
// that its command finished: a pipe's completion carries its report, with a
// compact view of up to MaxAgentView bytes, escaped.
const endsBudget = 2*MaxAgentView + 64<<10

// maxTrailingRequests bounds the requests read after a completion. A stop
// asked as the command completes can be recorded just after it; there are
// two kinds of request, each recorded once.
const maxTrailingRequests = 4

// finishedFromEnds reads how a finished command ended from the ends of its
// journal, without replaying it: its last status, when that says it is done
// and only requests follow it, and the host its first record registered it
// with. That is exactly what replaying the whole journal gives for such a
// command: the last status wins, no output follows a completion to move its
// offset, and only the first record names a host (but for a command that was
// queued for memory, which is replayed).
//
// ok is false for anything else (no completion, an incomplete or unreadable
// last record, a journal that cannot be read this way), and the caller
// replays the journal.
func finishedFromEnds(path string) (state Status, host string, ok bool) {
	var last *Status
	trailing := 0
	first, ok, err := journal.Ends(path, endsBudget, func(record journal.Record) bool {
		var output replayed
		if json.Unmarshal(record.Value, &output) != nil {
			return false
		}
		if output.Status != nil {
			last = output.Status
			return false
		}
		trailing++
		return output.Type == "request" && trailing <= maxTrailingRequests
	})
	if err != nil || !ok || last == nil || !last.Done || last.ID == "" {
		return Status{}, "", false
	}
	var registered replayed
	if json.Unmarshal(first.Value, &registered) != nil || registered.Type != "registered" || registered.Status == nil || registered.Status.Queued != "" {
		// A command that waited for memory names its host when it starts,
		// in a later record: its replay finds it.
		return Status{}, "", false
	}
	return *last, registered.Host, true
}
