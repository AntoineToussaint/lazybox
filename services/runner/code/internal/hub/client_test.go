package hub

import (
	"bytes"
	"context"
	"crypto/ed25519"

	"net/http"

	"net/http/httptest"

	"os"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/internal/hub/wire"
	_ "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen" // both API descriptors must coexist
	"google.golang.org/protobuf/proto"
)

func TestEnrollmentAndDiscovery(t *testing.T) {
	ctx := t.Context()
	mux := http.NewServeMux()
	const token = "enr_fixture.secret"
	var entry *pb.Runner
	var last int64
	verify := func(s *pb.SignedStatement) *pb.RunnerStatement {
		st := new(pb.RunnerStatement)
		if err := proto.Unmarshal(s.Statement, st); err != nil {
			t.Error(err)
		}
		pub := st.GetEnrollment().GetKeys().GetSigningPublicKey()
		if entry != nil {
			pub = entry.Keys.SigningPublicKey
		}
		if len(pub) != 32 || !ed25519.Verify(pub, append([]byte("lazybox-hub-statement-v1\x00"), s.Statement...), s.Signature) || st.IssuedAt.AsTime().UnixMicro() <= last {
			t.Error("invalid or stale statement")
		}
		last = st.IssuedAt.AsTime().UnixMicro()
		return st
	}
	mux.Handle(person+"CreateEnrollmentToken", connect.NewUnaryHandler(person+"CreateEnrollmentToken", func(context.Context, *connect.Request[pb.CreateEnrollmentTokenRequest]) (*connect.Response[pb.CreateEnrollmentTokenResponse], error) {
		return connect.NewResponse(&pb.CreateEnrollmentTokenResponse{Secret: token, Token: &pb.EnrollmentToken{TokenId: "enr_fixture"}}), nil
	}))
	mux.Handle(machine+"Enroll", connect.NewUnaryHandler(machine+"Enroll", func(_ context.Context, req *connect.Request[pb.EnrollRequest]) (*connect.Response[pb.EnrollResponse], error) {
		en := verify(req.Msg.Statement).GetEnrollment()
		if req.Msg.Token != token || en.TokenId != "enr_fixture" || en.Version != "v1" || bytes.Equal(en.Keys.SigningPublicKey, en.Keys.LinkStaticPublicKey) {
			t.Error("wrong enrollment")
		}
		entry = &pb.Runner{RunnerId: "id", LinkRunnerId: en.LinkRunnerId, Keys: en.Keys}
		return connect.NewResponse(&pb.EnrollResponse{Runner: entry, HeartbeatIntervalSeconds: 30}), nil
	}))
	mux.Handle(machine+"Heartbeat", connect.NewUnaryHandler(machine+"Heartbeat", func(_ context.Context, req *connect.Request[pb.HeartbeatRequest]) (*connect.Response[pb.HeartbeatResponse], error) {
		st := verify(req.Msg.Statement)
		if st.RunnerId != "id" || st.GetHeartbeat() == nil {
			t.Error("wrong heartbeat")
		}
		entry.Presence = pb.Presence_PRESENCE_ONLINE
		return connect.NewResponse(&pb.HeartbeatResponse{HeartbeatIntervalSeconds: 30}), nil
	}))
	mux.Handle(person+"ListRunners", connect.NewUnaryHandler(person+"ListRunners", func(context.Context, *connect.Request[pb.ListRunnersRequest]) (*connect.Response[pb.ListRunnersResponse], error) {
		return connect.NewResponse(&pb.ListRunnersResponse{Runners: []*pb.Runner{entry}}), nil
	}))
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if r.URL.Path == person+"ListRunners" || r.URL.Path == person+"CreateEnrollmentToken" {
			if auth != "Bearer owner" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		} else if auth != "" {
			t.Error("session leaked to machine route")
		}
		mux.ServeHTTP(w, r)
	}))
	defer server.Close()
	client := server.Client()
	bearer := "revoked"
	session := func(context.Context) (string, error) { return bearer, nil }
	d, err := NewDirectory(server.URL, client.Transport, session)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.Token(ctx, ""); err == nil {
		t.Fatal("revoked session")
	}
	bearer = "owner"
	secret, err := d.Token(ctx, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	open := func() *Runner {
		r, err := OpenRunner(state, server.URL, "link", client.Transport)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := open()
	pin, _, err := r.Enroll(ctx, secret, "box", "v1")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(r.file)
	if err != nil || bytes.Contains(data, []byte(token)) {
		t.Fatal("unsafe state")
	}
	if _, err = open().Heartbeat(ctx, "v1"); err != nil {
		t.Fatal(err)
	}
	list, err := d.Discover(ctx, []Pin{pin})
	if err != nil || len(list) != 1 || !list[0].Verified || !list[0].Online {
		t.Fatalf("discovery %v %v", list, err)
	}
	pin.LinkFingerprint = "substitution"
	if _, err = d.Discover(ctx, []Pin{pin}); err == nil {
		t.Fatal("substituted key accepted")
	}
	if _, err = OpenRunner(state, server.URL, "other", client.Transport); err == nil {
		t.Fatal("identity changed")
	}
	if _, err = NewDirectory("http://insecure.invalid", client.Transport, session); err == nil {
		t.Fatal("insecure gateway")
	}
}
