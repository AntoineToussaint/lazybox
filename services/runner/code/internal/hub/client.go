package hub

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/internal/hub/wire"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/link"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const person = "/lazybox.hub.v1.HubService/"
const machine = "/lazybox.hub.v1.RunnerService/"

// endpoint is a configured gateway or machine route, never a discovered address.
type endpoint struct {
	session func(context.Context) (string, error)
	client  *http.Client
	base    string
}

func newEndpoint(base string, c *http.Client) (endpoint, error) {
	u, err := url.Parse(base)
	if c == nil || err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return endpoint{}, errors.New("approved HTTPS Hub endpoint required")
	}
	client := *c
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return endpoint{client: &client, base: strings.TrimRight(base, "/")}, nil
}
func rpc[Req, Res any](ctx context.Context, e endpoint, path string, req *Req) (*Res, error) {
	request := connect.NewRequest(req)
	if e.session != nil {
		token, err := e.session(ctx)
		if err != nil {
			return nil, err
		}
		if token == "" || strings.ContainsAny(token, " \t\r\n") {
			return nil, errors.New("a signed-in host session is required")
		}
		request.Header().Set("Authorization", "Bearer "+token)
	}
	res, err := connect.NewClient[Req, Res](e.client, e.base+path).CallUnary(ctx, request)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

// Directory uses the host's signed-in session transport. Only the host
// supplies the person and organization, never the request body.
type Directory struct{ gateway endpoint }

func NewDirectory(gateway string, transport http.RoundTripper, session func(context.Context) (string, error)) (Directory, error) {
	if session == nil {
		return Directory{}, errors.New("missing host session")
	}
	e, err := newEndpoint(gateway, &http.Client{Transport: transport})
	e.session = session
	return Directory{e}, err
}

// Token returns a single-use bootstrap secret. Transfer it over the
// independently trusted link, without persisting it in Runner state.
func (d Directory) Token(ctx context.Context, label string) (string, error) {
	res, err := rpc[pb.CreateEnrollmentTokenRequest, pb.CreateEnrollmentTokenResponse](ctx, d.gateway, person+"CreateEnrollmentToken", &pb.CreateEnrollmentTokenRequest{Label: label})
	if err != nil {
		return "", err
	}
	id, secret, ok := strings.Cut(res.Secret, ".")
	if !ok || id == "" || secret == "" || id != res.Token.GetTokenId() {
		return "", errors.New("invalid Hub token response")
	}
	return res.Secret, nil
}

// Pin comes from independent bootstrap, never from discovery itself.
type Pin struct{ ID, LinkID, SigningFingerprint, LinkFingerprint string }

func (p Pin) matches(r *pb.Runner) bool {
	k := r.GetKeys()
	return p.ID != "" && p.LinkID != "" && p.ID == r.GetRunnerId() && p.LinkID == r.GetLinkRunnerId() && len(k.GetSigningPublicKey()) == 32 && len(k.GetLinkStaticPublicKey()) == 32 && p.SigningFingerprint == link.Fingerprint(k.SigningPublicKey) && p.LinkFingerprint == link.Fingerprint(k.LinkStaticPublicKey)
}

type Entry struct {
	ID, Name         string
	Verified, Online bool
}

// Discover returns display metadata only. Missing pins are unavailable,
// including removed Runners. A directory entry never grants access.
func (d Directory) Discover(ctx context.Context, pins []Pin) ([]Entry, error) {
	res, err := rpc[pb.ListRunnersRequest, pb.ListRunnersResponse](ctx, d.gateway, person+"ListRunners", &pb.ListRunnersRequest{})
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var entries []Entry
	for _, r := range res.Runners {
		if r.GetRunnerId() == "" || seen[r.RunnerId] {
			return nil, errors.New("ambiguous Runner identity")
		}
		seen[r.RunnerId] = true
		entry := Entry{ID: r.RunnerId, Name: r.Name, Online: r.Presence == pb.Presence_PRESENCE_ONLINE}
		for _, p := range pins {
			if p.ID == r.RunnerId {
				if !p.matches(r) {
					return nil, errors.New("Runner identity changed")
				}
				entry.Verified = true
			}
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

type runnerState struct {
	Seed                              []byte
	Last                              int64
	Base, LinkID, LinkFingerprint, ID string
}

// Runner serializes signing and delivery under the Runner's single-writer
// state ownership. Its machine transport has no host session cookies.
type Runner struct {
	mu      sync.Mutex
	route   endpoint
	file    string
	state   runnerState
	linkKey []byte
}

func OpenRunner(stateDir, base, linkID string, transport http.RoundTripper) (*Runner, error) {
	route, err := newEndpoint(base, &http.Client{Transport: transport})
	if err != nil {
		return nil, err
	}
	if stateDir == "" || linkID == "" {
		return nil, errors.New("missing Runner state or link identity")
	}
	key, err := link.LoadOrCreateRunnerKey(stateDir)
	if err != nil {
		return nil, err
	}
	r := &Runner{route: route, file: filepath.Join(stateDir, "hub-identity.json"), linkKey: key.Public}
	data, err := os.ReadFile(r.file)
	if errors.Is(err, os.ErrNotExist) {
		seed := make([]byte, ed25519.SeedSize)
		if _, err := rand.Read(seed); err != nil {
			return nil, err
		}
		r.state = runnerState{Seed: seed, Base: route.base, LinkID: linkID, LinkFingerprint: link.Fingerprint(key.Public)}
		if err := r.save(); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	} else {
		info, err := os.Lstat(r.file)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || json.Unmarshal(data, &r.state) != nil || len(r.state.Seed) != ed25519.SeedSize || r.state.Base != route.base || r.state.LinkID != linkID || r.state.LinkFingerprint != link.Fingerprint(key.Public) {
			return nil, errors.New("invalid or mismatched Hub identity")
		}
	}
	return r, nil
}

func (r *Runner) save() error {
	data, err := json.Marshal(r.state)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(r.file), ".hub-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), r.file)
}

func (r *Runner) sign(st *pb.RunnerStatement) (*pb.SignedStatement, error) {
	r.state.Last = max(time.Now().UnixMicro(), r.state.Last+1)
	if err := r.save(); err != nil {
		return nil, err
	}
	st.IssuedAt = timestamppb.New(time.UnixMicro(r.state.Last))
	raw, err := proto.Marshal(st)
	if err != nil {
		return nil, err
	}
	signature := ed25519.Sign(ed25519.NewKeyFromSeed(r.state.Seed), append([]byte("lazybox-hub-statement-v1\x00"), raw...))
	return &pb.SignedStatement{Statement: raw, Signature: signature}, nil
}

func (r *Runner) Enroll(ctx context.Context, token, name, version string) (Pin, time.Duration, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id, secret, ok := strings.Cut(token, ".")
	if !ok || !strings.HasPrefix(id, "enr_") || secret == "" || r.state.ID != "" {
		return Pin{}, 0, errors.New("invalid token or already enrolled")
	}
	pub := ed25519.NewKeyFromSeed(r.state.Seed).Public().(ed25519.PublicKey)
	keys := &pb.RunnerKeys{SigningPublicKey: pub, LinkStaticPublicKey: r.linkKey}
	st, err := r.sign(&pb.RunnerStatement{Body: &pb.RunnerStatement_Enrollment{Enrollment: &pb.Enrollment{TokenId: id, Name: name, Version: version, Keys: keys, LinkRunnerId: r.state.LinkID}}})
	if err != nil {
		return Pin{}, 0, err
	}
	res, err := rpc[pb.EnrollRequest, pb.EnrollResponse](ctx, r.route, machine+"Enroll", &pb.EnrollRequest{Token: token, Statement: st})
	if err != nil {
		return Pin{}, 0, err
	}
	p := Pin{res.Runner.GetRunnerId(), r.state.LinkID, link.Fingerprint(pub), r.state.LinkFingerprint}
	if !p.matches(res.Runner) {
		return Pin{}, 0, errors.New("Hub enrollment identity mismatch")
	}
	r.state.ID = p.ID
	if err := r.save(); err != nil {
		r.state.ID = ""
		return Pin{}, 0, err
	}
	return p, time.Duration(res.HeartbeatIntervalSeconds) * time.Second, nil
}

func (r *Runner) Heartbeat(ctx context.Context, version string) (time.Duration, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state.ID == "" {
		return 0, errors.New("Runner is not enrolled")
	}
	st, err := r.sign(&pb.RunnerStatement{RunnerId: r.state.ID, Body: &pb.RunnerStatement_Heartbeat{Heartbeat: &pb.HeartbeatReport{Version: version}}})
	if err != nil {
		return 0, err
	}
	res, err := rpc[pb.HeartbeatRequest, pb.HeartbeatResponse](ctx, r.route, machine+"Heartbeat", &pb.HeartbeatRequest{Statement: st})
	if err != nil {
		return 0, err
	}
	return time.Duration(res.HeartbeatIntervalSeconds) * time.Second, nil
}
