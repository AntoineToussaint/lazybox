package substrate

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitinspect"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/processguard"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/terminals"
	sh "github.com/AntoineToussaint/lazybox/services/runner/code/internal/sessionhost"
)

// HelperConfig comes from trusted actor bootstrap, never from a router request.
type HelperConfig struct {
	Assignment         Assignment
	Token, Root, State string
}
type helper struct {
	files collections.CheckoutFiles
	HelperConfig
	mu      sync.Mutex
	current *session
}
type session struct {
	client      *sh.Client
	lease       string
	spawned     bool
	writers     map[string]uint64
	writerOrder []string
	uncertain   bool
	poll        sync.Mutex
	pending     response
}

func NewHelper(c HelperConfig) (http.Handler, error) {
	if !filepath.IsAbs(c.Root) || !filepath.IsAbs(c.State) || c.Assignment.UID == "" || c.Assignment.Generation == 0 || c.Assignment.Name != c.Assignment.ActorName() || len(c.Token) < 32 {
		return nil, errors.New("invalid actor bootstrap")
	}
	if err := os.MkdirAll(c.State, 0700); err != nil {
		return nil, err
	}
	if info, err := os.Stat(c.Root); err != nil || !info.IsDir() {
		return nil, errors.New("actor checkout unavailable")
	}
	files, err := collections.OpenCheckoutFiles(c.Assignment.Workspace, c.Root)
	if err != nil {
		return nil, err
	}
	return &helper{HelperConfig: c, files: files}, nil
}

func (h *helper) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+h.Token)) != 1 {
		w.WriteHeader(403)
		return
	}
	var q request
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil || json.Unmarshal(data, &q) != nil || q.Assignment != h.Assignment {
		w.WriteHeader(403)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var out response
	switch q.Op {
	case "verify":
	case "read":
		out.File, err = h.files.ReadFile(ctx, h.Assignment.Workspace, q.Path)
	case "write":
		out.File, err = h.files.SaveFile(ctx, h.Assignment.Workspace, q.Path, string(q.Data), q.Expected)
	case "search":
		out.Matches, out.Truncated, out.Indexed, err = h.files.SearchFiles(ctx, h.Assignment.Workspace, q.Path, q.Limit)
	case "changes":
		out.Changes, err = (gitinspect.Git{}).Status(ctx, h.Root)
	case "diff":
		out.Diff, err = (gitinspect.Git{}).Diff(ctx, h.Root, q.Path, q.Staged)
	case "run":
		out.Data, out.Code, err = h.run(ctx, q.Args)
	default:
		out, err = h.host(ctx, q)
	}
	switch {
	case errors.Is(err, errInputFenced):
		w.WriteHeader(http.StatusLocked)
		return
	case errors.Is(err, collections.ErrFileChanged):
		w.WriteHeader(412)
		return
	case errors.Is(err, sh.ErrSuperseded):
		w.WriteHeader(409)
		return
	case errors.Is(err, os.ErrNotExist):
		out = response{Code: missing}
	case err != nil:
		w.WriteHeader(422)
		return
	}
	out.Assignment = h.Assignment
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(out)
}

var refused = errors.New("actor operation refused")

// checkSurvivor runs after helper replacement. Only a confirmed absence
// or exit permits discarding the record. A probe failure remains retryable.
func (h *helper) checkSurvivor(ctx context.Context, id string) error {
	d, err := sh.Describe(h.State, id)
	if err != nil {
		return err
	}
	if d.Owner != h.Assignment.Workspace || d.Kind != "terminal" || d.ID != id {
		return refused
	}
	st, err := sh.Probe(ctx, h.State, id)
	if sh.Gone(err) {
		return os.ErrNotExist
	}
	if err != nil || !st.Exited {
		return err
	}
	if err = sh.Stop(ctx, h.State, id); err != nil && !sh.Gone(err) {
		return err
	}
	return os.ErrNotExist
}

func (h *helper) host(ctx context.Context, q request) (response, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var r response
	var err error
	s := h.current
	switch q.Op {
	case "hosts":
		r.Hosts, err = sh.Hosts(h.State)
	case "probe":
		r.Status, err = sh.Probe(ctx, h.State, q.ID)
	case "describe":
		r.Description, err = sh.Describe(h.State, q.ID)
	case "held":
		r.Held = sh.Held(h.State, q.ID)
	case "stop":
		err = sh.Stop(ctx, h.State, q.ID)
		if err == nil && s != nil && q.ID == s.client.ID() {
			_ = s.client.Detach()
			h.current = nil
		}
	case "forget":
		if s != nil && q.ID == s.client.ID() {
			return r, refused
		}
		err = sh.Forget(h.State, q.ID)
	case "launch", "attach":
		var c *sh.Client
		if q.Op == "launch" {
			ids, e := sh.Hosts(h.State)
			if s != nil || e != nil || len(ids) != 0 {
				return r, refused
			}
			c, err = sh.Launch(ctx, h.State, sh.Options{Kind: "terminal", Owner: h.Assignment.Workspace, BufferLimit: 4 << 20})
		} else {
			if s != nil && q.ID != s.client.ID() {
				return r, refused
			}
			if s == nil {
				if err := h.checkSurvivor(ctx, q.ID); err != nil {
					return r, err
				}
			}
			c, err = sh.Attach(ctx, h.State, q.ID, q.Seq)
			if sh.Gone(err) {
				if s != nil {
					_ = s.client.Detach()
					h.current = nil
				}
				return r, os.ErrNotExist
			}
		}
		if err != nil {
			return r, err
		}
		next := &session{client: c, lease: rand.Text(), writers: map[string]uint64{}, spawned: c.Spawned()}
		if s != nil {
			_ = s.client.Detach()
			next.writers = s.writers
			next.writerOrder = s.writerOrder
			next.uncertain = s.uncertain
		} else if q.Op == "attach" {
			// Lost receipts make even a correctly sequenced retry ambiguous.
			// Preserve output and cancellation, but never accept more input.
			next.uncertain = true
		}
		h.current = next
		r.ID, r.Lease, r.Spawned = c.ID(), next.lease, next.spawned
		r.Data, r.Produced = c.Scrollback()
	default:
		if s == nil || s.client.ID() != q.ID || q.Lease == "" || q.Lease != s.lease {
			return r, sh.ErrSuperseded
		}
		switch q.Op {
		case "spawn", "resize":
			if !terminals.ValidSize(q.Size.Cols, q.Size.Rows) {
				return r, refused
			}
			if q.Op == "resize" {
				err = s.client.Resize(q.Size)
			} else {
				if s.spawned {
					return r, refused
				}
				err = s.client.Spawn(ctx, sh.Spec{Path: "/bin/sh", Cwd: h.Root, Env: h.env(), Terminal: &q.Size})
				s.spawned = err == nil
			}
		case "next":
			if !s.spawned {
				return r, refused
			}
			h.mu.Unlock()
			r, err = s.next(ctx, q.Seq)
			h.mu.Lock()
			if h.current != s || q.Lease != s.lease {
				return response{}, sh.ErrSuperseded
			}
		case "input":
			if s.uncertain {
				return r, errInputFenced
			}
			last, known := s.writers[q.Writer]
			if !s.spawned || q.Writer == "" || len(q.Writer) > 256 || len(q.Data) == 0 || len(q.Data) > sh.InputLimit {
				return r, refused
			}
			if !known || q.Seq > last {
				err = s.client.Input(q.Data)
				if err != nil {
					s.uncertain = true
				} else {
					s.remember(q.Writer, q.Seq)
				}
			}
		case "terminate":
			err = s.client.Terminate()
		case "release":
			err = s.client.Release()
		case "detach":
			s.lease = ""
			err = s.client.Detach()
			if st, e := sh.Probe(ctx, h.State, q.ID); (e == nil && st.Exited) || sh.Gone(e) {
				h.current = nil
			}
		default:
			return r, refused
		}
	}
	return r, err
}

const writerLimit = 256

// Keep a bounded retry window across attaches. As in Terminal.WriteOnce,
// new views displace the oldest writer, never a receipt for each keystroke.
func (s *session) remember(writer string, seq uint64) {
	if _, known := s.writers[writer]; !known {
		if len(s.writerOrder) == writerLimit {
			delete(s.writers, s.writerOrder[0])
			s.writerOrder = s.writerOrder[1:]
		}
		s.writerOrder = append(s.writerOrder, writer)
	}
	s.writers[writer] = seq
}

func (s *session) next(ctx context.Context, ack uint64) (response, error) {
	s.poll.Lock()
	defer s.poll.Unlock()
	if m := s.pending.Message; m != nil {
		if ack < m.Seq {
			return s.pending, nil
		}
		if ack != m.Seq {
			return response{}, refused
		}
		if err := s.client.Ack(ack); err != nil {
			return response{}, err
		}
		s.pending = response{}
	}
	if s.pending.Exit != nil {
		return s.pending, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	m, exit, err := s.client.Next(ctx)
	if errors.Is(err, context.DeadlineExceeded) {
		return response{}, nil
	}
	s.pending = response{Message: m, Exit: exit}
	return s.pending, err
}

const fileLimit = 1 << 20

func (h *helper) env() []string {
	return []string{"HOME=" + h.Root, "PATH=" + os.Getenv("PATH"), "TERM=xterm-256color", "GIT_TERMINAL_PROMPT=0"}
}

type bounded struct{ bytes.Buffer }

func (b *bounded) Write(data []byte) (int, error) {
	if len(data) > fileLimit-b.Len() {
		return 0, refused
	}
	return b.Buffer.Write(data)
}

func (h *helper) run(ctx context.Context, args []string) ([]byte, int, error) {
	if len(args) == 0 {
		return nil, 0, refused
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env, cmd.Dir = h.env(), h.Root
	var output bounded
	cmd.Stdout, cmd.Stderr = &output, &output
	guard, err := processguard.Start(cmd)
	if err != nil {
		return nil, 0, err
	}
	stop := context.AfterFunc(ctx, func() { _ = guard.Stop() })
	defer stop()
	result, err := guard.Wait()
	if err != nil || result.Error != "" || result.Cancelled {
		return nil, 0, refused
	}
	return output.Bytes(), result.ExitCode, nil
}
