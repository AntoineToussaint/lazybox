// Package substrate binds one Runner workspace to one Agent Substrate actor.
// The caller owns grant checks, authenticated control and router transports,
// and provisioning the matching identity to the actor.
package substrate

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/atomicfile"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitinspect"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/ownerlock"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/terminals"
	api "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

type Control interface {
	GetActor(context.Context, *api.GetActorRequest, ...grpc.CallOption) (*api.Actor, error)
	CreateActor(context.Context, *api.CreateActorRequest, ...grpc.CallOption) (*api.Actor, error)
	GetActorTemplate(context.Context, *api.GetActorTemplateRequest, ...grpc.CallOption) (*api.ActorTemplate, error)
}

var _ Control = (api.ControlClient)(nil)

type Placement struct {
	Runner, Workspace, Atespace, Template, Digest string
	Generation                                    uint64
}
type Assignment struct {
	Placement
	Name, UID string
}
type record struct {
	Assignment
	Desired, Observed string
}
type Config struct {
	Placement
	State, Router string
	Control       Control
	Transport     http.RoundTripper
	// Credential supplies a per-assignment secret. Never sent to the control API.
	Credential func(context.Context, Assignment) (string, error)
}

type Workspace struct {
	backend   *backend
	lock      *ownerlock.Lock
	terminals *terminals.Manager
}

var shortName = regexp.MustCompile("^[a-z][a-z0-9-]{0,61}[a-z0-9]$|^[a-z]$")

// TemplateDigest pins the complete approved v1.0.1 template including its UID
// and revision. Compute from GetActorTemplate during approval.
func TemplateDigest(t *api.ActorTemplate) (string, error) {
	if t.GetMetadata().GetUid() == "" {
		return "", errors.New("missing template identity")
	}
	b, err := (proto.MarshalOptions{Deterministic: true}).Marshal(t)
	return fmt.Sprintf("sha256:%x", sha256.Sum256(b)), err
}

func (p Placement) ActorName() string {
	// Stable even across generation changes. A new generation cannot fork a tree.
	return fmt.Sprintf("lb-%x", sha256.Sum256([]byte(p.Workspace)))[:55]
}

// Open reconciles before touching the router. Retry Open after pending capacity.
// No actor with a recorded UID is ever recreated automatically.
func Open(ctx context.Context, c Config) (*Workspace, error) {
	u, err := url.Parse(c.Router)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		!filepath.IsAbs(c.State) || c.Control == nil || c.Credential == nil || c.Transport == nil ||
		c.Runner == "" || c.Workspace == "" || c.Generation == 0 || !shortName.MatchString(c.Atespace) || !shortName.MatchString(c.Template) {
		return nil, errors.New("invalid hosted workspace configuration")
	}
	dir := filepath.Join(c.State, c.ActorName())
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := ownerlock.Acquire(filepath.Join(dir, "owner"))
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = lock.Release()
		}
	}()
	a, err := reconcile(ctx, c, filepath.Join(dir, "assignment.json"))
	if err != nil {
		return nil, err
	}
	b := &backend{cursorPath: filepath.Join(dir, "cursor.json"), assignment: a, router: c.Router, credential: c.Credential, client: http.Client{Timeout: 12 * time.Second, Transport: c.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if _, err = b.call(ctx, request{Op: "verify"}); err != nil {
		return nil, err
	}
	m, err := terminals.OpenOn(filepath.Join(dir, "terminals"), dir, terminals.Options{MaxLive: 1}, b)
	if err != nil {
		return nil, err
	}
	ok = true
	return &Workspace{b, lock, m}, nil
}

func reconcile(ctx context.Context, c Config, path string) (Assignment, error) {
	var r record
	save := func() error {
		b, err := json.Marshal(r)
		if err != nil {
			return err
		}
		return atomicfile.WriteFile(path, b)
	}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		r = record{Assignment: Assignment{Placement: c.Placement, Name: c.ActorName()}, Desired: "running", Observed: "allocating"}
		if err = save(); err != nil {
			return Assignment{}, err
		}
	case err != nil:
		return Assignment{}, err
	case json.Unmarshal(data, &r) != nil || r.Placement != c.Placement || r.Name != c.ActorName() || r.Desired != "running" || r.Observed == "blocked" || r.Observed == "" || r.UID == "" && r.Observed != "allocating":
		return Assignment{}, errors.New("workspace assignment fenced")
	}
	template := &api.ObjectRef{Atespace: c.Atespace, Name: c.Template}
	t, err := c.Control.GetActorTemplate(ctx, &api.GetActorTemplateRequest{ActorTemplate: template})
	if err != nil {
		return Assignment{}, err
	}
	digest, err := TemplateDigest(t)
	if err != nil || digest != c.Digest || t.Metadata.Name != c.Template || t.Metadata.Atespace != c.Atespace {
		return Assignment{}, errors.New("unapproved actor template")
	}
	get := func() (*api.Actor, error) {
		return c.Control.GetActor(ctx, &api.GetActorRequest{Actor: &api.ObjectRef{Atespace: c.Atespace, Name: r.Name}})
	}
	actor, err := get()
	if status.Code(err) == codes.NotFound && r.UID == "" {
		actor, err = c.Control.CreateActor(ctx, &api.CreateActorRequest{Actor: &api.Actor{Metadata: &api.ResourceMetadata{Atespace: c.Atespace, Name: r.Name}, ActorTemplate: template}})
		if err != nil {
			createErr := err
			actor, err = get()
			if err != nil {
				return Assignment{}, errors.Join(createErr, err)
			}
		}
	}
	if err != nil {
		return Assignment{}, err
	}
	m := actor.GetMetadata()
	if m.GetName() != r.Name || m.GetAtespace() != c.Atespace || m.GetUid() == "" || m.GetDeleteTime() != nil || r.UID != "" && r.UID != m.Uid || !proto.Equal(actor.GetActorTemplate(), template) || actor.SourceTag != nil {
		r.Observed = "blocked"
		return Assignment{}, errors.Join(errors.New("conflicting actor identity"), save())
	}
	r.UID = m.Uid
	state := actor.GetStatus().GetState()
	r.Observed = state.String()
	if err = save(); err != nil {
		return Assignment{}, err
	}
	if state != api.ActorState_ACTOR_STATE_RUNNING {
		return Assignment{}, fmt.Errorf("actor unavailable: %s", state)
	}
	return r.Assignment, nil
}

func (w *Workspace) Start(key string, cols, rows uint16) (*terminals.Terminal, error) {
	return w.terminals.Start(terminals.Spec{CollectionID: w.backend.assignment.Workspace, Cwd: "/", Shell: "/bin/sh", Cols: cols, Rows: rows}, key)
}

func (w *Workspace) Terminal(id string) (*terminals.Terminal, error) { return w.terminals.Get(id) }

func (w *Workspace) List() []terminals.Status {
	return w.terminals.List(w.backend.assignment.Workspace)
}

func (w *Workspace) Detach() error {
	err := w.terminals.Detach()
	w.backend.closed.Store(true)
	return errors.Join(err, w.lock.Release())
}

func (w *Workspace) ID() string { return w.backend.assignment.Workspace }

func (w *Workspace) CloseTerminal(ctx context.Context, id string) error {
	_, err := w.terminals.Discard(ctx, id)
	return err
}

func (w *Workspace) ReadFile(ctx context.Context, id, path string) (collections.FilePreview, error) {
	if id != w.ID() {
		return collections.FilePreview{}, os.ErrNotExist
	}
	r, err := w.backend.call(ctx, request{Op: "read", Path: path})
	return r.File, err
}

func (w *Workspace) SaveFile(ctx context.Context, id, path, text, expected string) (collections.FilePreview, error) {
	if id != w.ID() {
		return collections.FilePreview{}, os.ErrNotExist
	}
	r, err := w.backend.call(ctx, request{Op: "write", Path: path, Data: []byte(text), Expected: expected})
	return r.File, err
}

func (w *Workspace) SearchFiles(ctx context.Context, id, query string, limit int) ([]collections.FileMatch, bool, int, error) {
	if id != w.ID() {
		return nil, false, 0, os.ErrNotExist
	}
	r, err := w.backend.call(ctx, request{Op: "search", Path: query, Limit: limit})
	return r.Matches, r.Truncated, r.Indexed, err
}

func (w *Workspace) Diff(ctx context.Context, path string, staged bool) (gitinspect.Diff, error) {
	r, err := w.backend.call(ctx, request{Op: "diff", Path: path, Staged: staged})
	return r.Diff, err
}

func (w *Workspace) Changes(ctx context.Context) (gitinspect.Status, error) {
	r, err := w.backend.call(ctx, request{Op: "changes"})
	return r.Changes, err
}

// Run executes bounded foreground commands, including Git and search, in the actor.
func (w *Workspace) Run(ctx context.Context, argv ...string) ([]byte, int, error) {
	r, err := w.backend.call(ctx, request{Op: "run", Args: argv})
	return r.Data, r.Code, err
}
