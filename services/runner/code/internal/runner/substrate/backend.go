package substrate

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/atomicfile"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitinspect"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	sh "github.com/AntoineToussaint/lazybox/services/runner/code/internal/sessionhost"
)

const maxBody = 8 << 20

type request struct {
	Expected                    string
	Limit                       int
	Staged                      bool
	Assignment                  Assignment
	Op, ID, Lease, Writer, Path string
	Seq                         uint64
	Size                        sh.Size
	Data                        []byte
	Args                        []string
}
type response struct {
	File        collections.FilePreview
	Matches     []collections.FileMatch
	Indexed     int
	Truncated   bool
	Diff        gitinspect.Diff
	Changes     gitinspect.Status
	Assignment  Assignment
	ID, Lease   string
	Spawned     bool
	Produced    uint64
	Data        []byte
	Code        int
	Message     *sh.Message
	Exit        *sh.Exit
	Hosts       []string
	Status      sh.Status
	Description sh.Description
	Held        bool
}
type backend struct {
	cursorPath string
	assignment Assignment
	router     string
	client     http.Client
	credential func(context.Context, Assignment) (string, error)
	closed     atomic.Bool
}

var errInputFenced = errors.New("terminal input cannot be verified; close this terminal and start a new one")
var errTransport = errors.New("actor transport interrupted; operation outcome unknown")

func (b *backend) call(ctx context.Context, q request) (response, error) {
	var r response
	if b.closed.Load() {
		return r, sh.ErrSuperseded
	}
	q.Assignment = b.assignment
	raw, err := json.Marshal(q)
	if err != nil || len(raw) > maxBody {
		return r, errors.New("invalid actor request")
	}
	req, err := http.NewRequestWithContext(ctx, "POST", b.router, bytes.NewReader(raw))
	if err != nil {
		return r, err
	}
	token, err := b.credential(ctx, b.assignment)
	if err != nil || len(token) < 32 {
		return r, errors.New("actor credential unavailable")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("ate-target-actor", q.Assignment.Atespace+"/"+q.Assignment.Name)
	req.Header.Set("Content-Type", "application/json")
	res, err := b.client.Do(req)
	if err != nil {
		return r, errTransport
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusLocked:
		return r, errInputFenced
	case http.StatusPreconditionFailed:
		return r, collections.ErrFileChanged
	case http.StatusConflict:
		return r, sh.ErrSuperseded
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout, http.StatusTooManyRequests:
		if q.Op == "next" {
			return r, errTransport
		}
		fallthrough
	default:
		return r, fmt.Errorf("actor %s failed (HTTP %d)", q.Op, res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil || len(body) > maxBody || json.Unmarshal(body, &r) != nil {
		return response{}, errTransport
	}
	if r.Assignment != b.assignment {
		return response{}, sh.ErrSuperseded
	}
	if r.Code == missing {
		return response{}, os.ErrNotExist
	}
	return r, nil
}

const missing = -100

func (b *backend) Name() string { return "substrate" }

func (b *backend) connect(ctx context.Context, q request) (sh.TerminalConnection, error) {
	r, err := b.call(ctx, q)
	if err != nil {
		return nil, err
	}
	if r.ID == "" || r.Lease == "" || q.ID != "" && q.ID != r.ID {
		return nil, errors.New("invalid actor session")
	}
	if q.Op == "attach" {
		data, err := os.ReadFile(b.cursorPath)
		if err == nil {
			var previous cursor
			if json.Unmarshal(data, &previous) != nil || previous.ID == "" || previous.ID == r.ID && previous.Offset > r.Produced {
				return nil, errors.New("actor output cursor regressed or is corrupt")
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	lifetime, cancel := context.WithCancel(context.Background())
	return &connection{cursor: cursor{ID: r.ID, Offset: r.Produced}, b: b, welcome: r, lifetime: lifetime, cancel: cancel, writer: rand.Text()}, nil
}

func (b *backend) Launch(ctx context.Context, _ string, o sh.Options) (sh.TerminalConnection, error) {
	if o.Kind != "terminal" || o.Owner != b.assignment.Workspace {
		return nil, errors.New("actor requires workspace terminal")
	}
	return b.connect(ctx, request{Op: "launch"})
}

func (b *backend) Attach(ctx context.Context, _, id string, ack uint64) (sh.TerminalConnection, error) {
	return b.connect(ctx, request{Op: "attach", ID: id, Seq: ack})
}

func (b *backend) Stop(ctx context.Context, _, id string) error {
	_, err := b.call(ctx, request{Op: "stop", ID: id})
	return err
}

func (b *backend) Probe(ctx context.Context, _, id string) (sh.Status, error) {
	r, err := b.call(ctx, request{Op: "probe", ID: id})
	return r.Status, err
}

func (b *backend) Hosts(string) ([]string, error) {
	r, err := b.call(context.Background(), request{Op: "hosts"})
	return r.Hosts, err
}

func (b *backend) Forget(_, id string) error {
	_, err := b.call(context.Background(), request{Op: "forget", ID: id})
	return err
}

func (b *backend) Held(_, id string) bool {
	r, err := b.call(context.Background(), request{Op: "held", ID: id})
	return err != nil || r.Held
}

func (b *backend) Describe(_, id string) (sh.Description, error) {
	r, err := b.call(context.Background(), request{Op: "describe", ID: id})
	return r.Description, err
}

// Host scrollback is authoritative for terminal views. Check the last
// delivered byte offset before accepting an actor after Runner replacement.
type cursor struct {
	ID     string
	Offset uint64
}
type connection struct {
	cursor     cursor
	b          *backend
	welcome    response
	lifetime   context.Context
	cancel     context.CancelFunc
	writer     string
	input, ack atomic.Uint64
}

func (c *connection) ID() string { return c.welcome.ID }

func (c *connection) Spawned() bool { return c.welcome.Spawned }

func (c *connection) Scrollback() ([]byte, uint64) { return c.welcome.Data, c.welcome.Produced }

func (c *connection) send(ctx context.Context, q request) (response, error) {
	q.ID, q.Lease = c.ID(), c.welcome.Lease
	return c.b.call(ctx, q)
}

func (c *connection) Spawn(ctx context.Context, s sh.Spec) error {
	if s.Terminal == nil || len(s.Env) != 0 || len(s.Args) != 0 || s.Path != "/bin/sh" || s.Cwd != "/" {
		return errors.New("unsupported actor shell")
	}
	_, err := c.send(ctx, request{Op: "spawn", Size: *s.Terminal})
	return err
}

func (c *connection) Input(data []byte) error { return c.InputOnce(c.writer, c.input.Add(1), data) }

func (c *connection) InputOnce(writer string, seq uint64, data []byte) error {
	_, err := c.send(c.lifetime, request{Op: "input", Data: data, Writer: writer, Seq: seq})
	return err
}

func (c *connection) Resize(size sh.Size) error {
	_, err := c.send(c.lifetime, request{Op: "resize", Size: size})
	return err
}

func (c *connection) Terminate() error {
	// The output poll can observe exit and detach before the actor's
	// terminate response arrives. Keep this single lease-bound request
	// alive through reader cleanup, without replaying an uncertain write.
	if c.lifetime.Err() != nil {
		return sh.ErrSuperseded
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.lifetime), c.b.client.Timeout)
	defer cancel()
	_, err := c.send(ctx, request{Op: "terminate"})
	return err
}

func (c *connection) Release() error {
	_, err := c.send(c.lifetime, request{Op: "release"})
	return err
}

func (c *connection) Detach() error {
	c.cancel()
	_, err := c.send(context.Background(), request{Op: "detach"})
	return err
}

// The next poll carries the cumulative ACK. A lost response is safe to repeat.
func (c *connection) Ack(seq uint64) error { c.ack.Store(seq); return nil }

func (c *connection) Next(ctx context.Context) (*sh.Message, *sh.Exit, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(c.lifetime, cancel)()
	// Only the cumulative-ACK poll is replayable. Keep the same lease
	// through outages until detach, cancellation or a definitive rejection.
	const initialDelay = 100 * time.Millisecond
	delay := initialDelay
	for {
		r, err := c.send(ctx, request{Op: "next", Seq: c.ack.Load()})
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if errors.Is(err, errTransport) {
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-time.After(delay):
				delay = min(2*delay, 5*time.Second)
			}
			continue
		}
		if r.Message != nil {
			var chunk sh.Chunk
			if r.Exit != nil || json.Unmarshal(r.Message.Line, &chunk) != nil || chunk.Channel != sh.TerminalChannel || r.Message.Seq <= c.ack.Load() {
				return nil, nil, errors.New("invalid actor output")
			}
			c.cursor.Offset += uint64(len(chunk.Data))
			raw, err := json.Marshal(c.cursor)
			if err != nil {
				return nil, nil, err
			}
			if err = atomicfile.WriteFile(c.b.cursorPath, raw); err != nil {
				return nil, nil, err
			}
		}
		if err != nil || r.Message != nil || r.Exit != nil {
			return r.Message, r.Exit, err
		}
		delay = initialDelay
	}
}
