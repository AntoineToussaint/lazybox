package mcpservers

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeService is a remote MCP server and its authorization server, as the
// MCP authorization specification describes them: it refuses an unsigned
// request and names its metadata, registers clients, and checks PKCE.
type fakeService struct {
	t   *testing.T
	srv *httptest.Server

	mu         sync.Mutex
	challenge  string
	redirect   string
	issued     int
	refreshes  int
	refuseNext bool
	expiresIn  int
	// block holds a refresh until closed; arrived says one is held.
	block   chan struct{}
	arrived chan struct{}
}

func newFakeService(t *testing.T) *fakeService {
	f := &fakeService{t: t, expiresIn: 3600}
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+f.srv.URL+`/.well-known/oauth-protected-resource/mcp"`)
		w.WriteHeader(http.StatusUnauthorized)
	})
	mux.HandleFunc("/.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"resource": f.srv.URL + "/mcp", "authorization_servers": []string{f.srv.URL + "/auth"}, "scopes_supported": []string{"read"}})
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server/auth", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"authorization_endpoint": f.srv.URL + "/auth/authorize", "token_endpoint": f.srv.URL + "/auth/token", "registration_endpoint": f.srv.URL + "/auth/register", "code_challenge_methods_supported": []string{"S256"}})
	})
	mux.HandleFunc("/auth/register", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Redirects []string `json:"redirect_uris"`
			Method    string   `json:"token_endpoint_auth_method"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if len(body.Redirects) != 1 || body.Method != "none" || !strings.HasPrefix(body.Redirects[0], "http://127.0.0.1:") {
			t.Errorf("registration %+v", body)
		}
		f.mu.Lock()
		f.redirect = body.Redirects[0]
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]string{"client_id": "client-1"})
	})
	mux.HandleFunc("/auth/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		f.mu.Lock()
		block, arrived := f.block, f.arrived
		f.mu.Unlock()
		if block != nil && r.Form.Get("grant_type") == "refresh_token" {
			arrived <- struct{}{}
			<-block
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Form.Get("client_id") != "client-1" || r.Form.Get("resource") != f.srv.URL+"/mcp" {
			t.Errorf("token request %v", r.Form)
		}
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if r.Form.Get("code") != "the-code" || base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
				return
			}
		case "refresh_token":
			if f.refuseNext {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant", "error_description": "revoked"})
				return
			}
			f.refreshes++
		}
		f.issued++
		json.NewEncoder(w).Encode(map[string]any{"access_token": fmt.Sprintf("access-%d", f.issued), "refresh_token": fmt.Sprintf("refresh-%d", f.issued), "expires_in": f.expiresIn})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

// authorize plays the person's browser on another computer: it signs in on
// the service and ends on the Runner's loopback address, which it cannot
// reach. Its address bar holds the answer.
func (f *fakeService) authorize(page string) string {
	u, err := url.Parse(page)
	if err != nil {
		f.t.Fatal(err)
	}
	q := u.Query()
	f.mu.Lock()
	f.challenge = q.Get("code_challenge")
	f.mu.Unlock()
	return q.Get("redirect_uri") + "?" + url.Values{"code": {"the-code"}, "state": {q.Get("state")}}.Encode()
}

// expireSoon makes the kept token of name due for a refresh.
func expireSoon(s *SignIns, name string) {
	s.mu.Lock()
	t := s.tokens[name]
	t.Expiry = time.Now().Add(time.Minute)
	s.tokens[name] = t
	s.mu.Unlock()
}

// browse plays the person's browser: it opens the authorization page, and
// the service sends it back to the Runner with a code.
func (f *fakeService) browse(page string) (int, string) {
	u, err := url.Parse(page)
	if err != nil {
		f.t.Fatal(err)
	}
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("client_id") != "client-1" || q.Get("scope") != "read" || q.Get("resource") != f.srv.URL+"/mcp" {
		f.t.Fatalf("authorization page %s", page)
	}
	f.mu.Lock()
	f.challenge = q.Get("code_challenge")
	f.mu.Unlock()
	res, err := http.Get(q.Get("redirect_uri") + "?" + url.Values{"code": {"the-code"}, "state": {q.Get("state")}}.Encode())
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

func waitState(t *testing.T, s *SignIns, server Server, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		state, problem := s.State(server)
		if state == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("state %q (%s), want %q", state, problem, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The Runner signs a server in once: discovery from the server's refusal,
// registration, the browser's return with PKCE, a kept token, and a refresh
// when it expires soon. Every agent then gets a header from it.
func TestSignInOnceThenEveryAgentGetsAFreshHeader(t *testing.T) {
	f := newFakeService(t)
	path := filepath.Join(t.TempDir(), "mcp-sign-ins.json")
	s, err := OpenSignIns(path)
	if err != nil {
		t.Fatal(err)
	}
	server := Server{Name: "notion", Transport: "http", URL: f.srv.URL + "/mcp", OAuth: true}
	if state, _ := s.State(server); state != NeedsSignIn {
		t.Fatalf("before signing in: %q", state)
	}
	ctx := context.Background()
	page, err := s.Start(ctx, server)
	if err != nil {
		t.Fatal(err)
	}
	if state, _ := s.State(server); state != SigningIn {
		t.Fatalf("while signing in: %q", state)
	}
	if code, body := f.browse(page); code != http.StatusOK || !strings.Contains(body, "signed in to notion") {
		t.Fatalf("the browser got %d %s", code, body)
	}
	waitState(t, s, server, SignedIn)
	header, err := s.Header(ctx, server)
	if err != nil || header["Authorization"] != "Bearer access-1" {
		t.Fatalf("header %v, %v", header, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("token file %v, %v", info, err)
	}

	// Kept across a Runner restart, and refreshed when it expires soon.
	again, err := OpenSignIns(path)
	if err != nil {
		t.Fatal(err)
	}
	again.mu.Lock()
	tok := again.tokens["notion"]
	tok.Expiry = time.Now().Add(time.Minute)
	again.tokens["notion"] = tok
	again.mu.Unlock()
	if header, err = again.Header(ctx, server); err != nil || header["Authorization"] != "Bearer access-2" || f.refreshes != 1 {
		t.Fatalf("after refresh %v, %v (%d refreshes)", header, err, f.refreshes)
	}
	// A changed URL is another server: it signs in again.
	moved := server
	moved.URL = f.srv.URL + "/other"
	if state, _ := again.State(moved); state != NeedsSignIn {
		t.Fatalf("a moved server is %q", state)
	}
	// A refused refresh asks for a new sign-in, and says why.
	again.mu.Lock()
	tok = again.tokens["notion"]
	tok.Expiry = time.Now().Add(time.Minute)
	again.tokens["notion"] = tok
	again.mu.Unlock()
	f.mu.Lock()
	f.refuseNext = true
	f.mu.Unlock()
	if header, err = again.Header(ctx, server); err != nil || header != nil {
		t.Fatalf("a revoked sign-in gave %v, %v", header, err)
	}
	if state, problem := again.State(server); state != NeedsSignIn || !strings.Contains(problem, "sign in again") {
		t.Fatalf("after revocation %q %q", state, problem)
	}
	if err = again.Forget("notion"); err != nil {
		t.Fatal(err)
	}
}

// A page from an old sign-in is refused, and a server without OAuth never
// signs in or gets a header.
func TestSignInRefusesAStalePageAndPlainServers(t *testing.T) {
	f := newFakeService(t)
	s, err := OpenSignIns(filepath.Join(t.TempDir(), "t.json"))
	if err != nil {
		t.Fatal(err)
	}
	server := Server{Name: "linear", Transport: "http", URL: f.srv.URL + "/mcp", OAuth: true}
	page, err := s.Start(context.Background(), server)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(page)
	res, err := http.Get(u.Query().Get("redirect_uri") + "?code=x&state=forged")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("a forged state got %d", res.StatusCode)
	}
	if state, _ := s.State(server); state != SigningIn {
		t.Fatalf("a forged page ended the sign-in: %q", state)
	}
	if err = s.Forget("linear"); err != nil {
		t.Fatal(err)
	}
	if state, _ := s.State(server); state != NeedsSignIn {
		t.Fatalf("after forgetting: %q", state)
	}
	plain := Server{Name: "plain", Transport: "http", URL: f.srv.URL + "/mcp"}
	if _, err = s.Start(context.Background(), plain); err == nil {
		t.Fatal("a server without OAuth started a sign-in")
	}
	if h, err := s.Header(context.Background(), plain); h != nil || err != nil {
		t.Fatalf("a plain server got %v, %v", h, err)
	}
}

// Every preset is a valid server; a token preset needs the token, and puts
// it in its header.
func TestPresetsAreValidServers(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Presets {
		if seen[p.ID] {
			t.Fatalf("preset %s twice", p.ID)
		}
		seen[p.ID] = true
		token := ""
		if p.Auth == "token" {
			if _, err := p.Server(""); err == nil {
				t.Fatalf("%s added without its token", p.ID)
			}
			token = "tok"
		}
		s, err := p.Server(token)
		if err != nil {
			t.Fatalf("%s: %v", p.ID, err)
		}
		if err = s.Validate(); err != nil {
			t.Fatalf("%s: %v", p.ID, err)
		}
		if p.Auth == "token" && s.Headers[p.TokenHeader] != p.TokenPrefix+"tok" {
			t.Fatalf("%s headers %v", p.ID, s.Headers)
		}
		if s.OAuth != (p.Auth == "oauth") || s.Preset != p.ID {
			t.Fatalf("%s: %+v", p.ID, s)
		}
	}
	if err := (Server{Name: "x", Transport: "stdio", Command: "x", OAuth: true}).Validate(); err == nil {
		t.Fatal("a local server signs in through the browser")
	}
	if err := (Server{Name: "x", Transport: "http", URL: "https://x", OAuth: true, Headers: map[string]string{"Authorization": "Bearer t"}}).Validate(); err == nil {
		t.Fatal("a signed-in server kept its own Authorization header")
	}
}

// A browser on another computer cannot reach the Runner's loopback address:
// the person pastes the address it ended on, and the sign-in finishes. An
// address from another sign-in is refused.
func TestSignInFinishesWithTheAddressPastedFromAnotherComputer(t *testing.T) {
	f := newFakeService(t)
	s, err := OpenSignIns(filepath.Join(t.TempDir(), "t.json"))
	if err != nil {
		t.Fatal(err)
	}
	server := Server{Name: "notion", Transport: "http", URL: f.srv.URL + "/mcp", OAuth: true}
	if err = s.Complete("notion", "http://127.0.0.1:1/callback?code=x&state=y"); err == nil {
		t.Fatal("completed a sign-in that was never started")
	}
	page, err := s.Start(context.Background(), server)
	if err != nil {
		t.Fatal(err)
	}
	ended := f.authorize(page)
	forged := strings.Replace(ended, "state=", "state=x", 1)
	if err = s.Complete("notion", forged); err == nil || !strings.Contains(err.Error(), "another sign-in") {
		t.Fatalf("a forged address: %v", err)
	}
	if err = s.Complete("notion", "  "+ended+"\n"); err != nil {
		t.Fatal(err)
	}
	waitState(t, s, server, SignedIn)
	if h, err := s.Header(context.Background(), server); err != nil || h["Authorization"] != "Bearer access-1" {
		t.Fatalf("header %v, %v", h, err)
	}
}

// A sign-out while a refresh is on its way stays a sign-out: the refreshed
// token is dropped, in memory and on disk.
func TestSignOutDuringARefreshStaysSignedOut(t *testing.T) {
	f := newFakeService(t)
	path := filepath.Join(t.TempDir(), "t.json")
	s, err := OpenSignIns(path)
	if err != nil {
		t.Fatal(err)
	}
	server := Server{Name: "notion", Transport: "http", URL: f.srv.URL + "/mcp", OAuth: true}
	page, err := s.Start(context.Background(), server)
	if err != nil {
		t.Fatal(err)
	}
	f.browse(page)
	waitState(t, s, server, SignedIn)
	expireSoon(s, "notion")
	f.mu.Lock()
	f.block, f.arrived = make(chan struct{}), make(chan struct{}, 1)
	f.mu.Unlock()
	type answer struct {
		h   map[string]string
		err error
	}
	got := make(chan answer, 1)
	go func() { h, err := s.Header(context.Background(), server); got <- answer{h, err} }()
	<-f.arrived
	if err = s.Forget("notion"); err != nil {
		t.Fatal(err)
	}
	close(f.block)
	a := <-got
	if a.err != nil || a.h != nil {
		t.Fatalf("a refresh after sign-out gave %v, %v", a.h, a.err)
	}
	if state, _ := s.State(server); state != NeedsSignIn {
		t.Fatalf("after sign-out and refresh: %q", state)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "access-") {
		t.Fatalf("the refreshed token was written back: %s", data)
	}
}

// A refresh of an old sign-in that the service refuses does not remove the
// sign-in that replaced it meanwhile.
func TestARefusedOldRefreshKeepsANewerSignIn(t *testing.T) {
	f := newFakeService(t)
	s, err := OpenSignIns(filepath.Join(t.TempDir(), "t.json"))
	if err != nil {
		t.Fatal(err)
	}
	server := Server{Name: "notion", Transport: "http", URL: f.srv.URL + "/mcp", OAuth: true}
	page, err := s.Start(context.Background(), server)
	if err != nil {
		t.Fatal(err)
	}
	f.browse(page)
	waitState(t, s, server, SignedIn)
	expireSoon(s, "notion")
	f.mu.Lock()
	f.block, f.arrived, f.refuseNext = make(chan struct{}), make(chan struct{}, 1), true
	f.mu.Unlock()
	got := make(chan map[string]string, 1)
	go func() { h, _ := s.Header(context.Background(), server); got <- h }()
	<-f.arrived
	// The person signs in again while the old refresh is held.
	page, err = s.Start(context.Background(), server)
	if err != nil {
		t.Fatal(err)
	}
	if code, body := f.browse(page); code != http.StatusOK {
		t.Fatalf("second sign-in: %d %s", code, body)
	}
	waitState(t, s, server, SignedIn)
	close(f.block)
	if h := <-got; h["Authorization"] != "Bearer access-2" {
		t.Fatalf("the held refresh answered %v, want the newer sign-in", h)
	}
	if state, _ := s.State(server); state != SignedIn {
		t.Fatalf("the refused old refresh signed the newer sign-in out: %q", state)
	}
}
