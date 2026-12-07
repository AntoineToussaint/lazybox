package mcpservers

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// A remote MCP server that signs in through the browser (Server.OAuth) is
// signed in by the Runner, once, for every agent: the MCP authorization
// flow (OAuth 2.1 with PKCE). The Runner finds the server's authorization
// server (RFC 9728 protected resource metadata, RFC 8414 server metadata),
// registers itself as a client (RFC 7591 dynamic client registration), and
// receives the browser's answer on a loopback address of its own (RFC 8252).
// It keeps the token in an owner-only file, refreshes it, and gives each
// agent a header valid when the agent connects (Header).
//
// Agents never run this flow, so it works the same whichever provider and
// subscription runs them: the Claude Agent SDK offers none, and a provider
// that does would keep one sign-in per subscription.

// Sign-in states, as the catalog shows them.
const (
	SignedIn    = "signed-in"
	NeedsSignIn = "needs-sign-in"
	SigningIn   = "signing-in"
)

// signInTimeout is how long a started sign-in waits for the browser.
const signInTimeout = 10 * time.Minute

// refreshMargin renews a token that expires sooner than this.
const refreshMargin = 2 * time.Minute

// Token is one server's sign-in.
type Token struct {
	AccessToken  string    `json:"accessToken"`
	RefreshToken string    `json:"refreshToken,omitempty"`
	Expiry       time.Time `json:"expiry,omitzero"`
	// What a refresh needs: the client the Runner registered, and where.
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret,omitempty"`
	TokenURL     string `json:"tokenUrl"`
	Resource     string `json:"resource,omitempty"`
	// URL is the server's URL when it signed in: a changed URL signs in again.
	URL string `json:"url"`
}

// usable reports whether the token can give a header now or after a refresh.
func (t Token) usable(serverURL string) bool {
	return t.AccessToken != "" && t.URL == serverURL && (t.RefreshToken != "" || t.Expiry.IsZero() || time.Now().Before(t.Expiry))
}

// SignIns signs servers in and keeps their tokens.
type SignIns struct {
	path string
	// HTTP talks to the servers; nil is http.DefaultClient with a timeout.
	HTTP *http.Client
	// Listen opens the loopback address the browser returns to; nil
	// listens on an address of 127.0.0.1 the system chooses.
	Listen func() (net.Listener, error)

	mu      sync.Mutex
	tokens  map[string]Token
	pending map[string]*pendingSignIn
	failed  map[string]string
	// generation counts each server's sign-ins and sign-outs: a refresh
	// started under one generation never lands in another (Header).
	generation map[string]uint64
	// refreshing serializes refreshes of one server: a refresh token may be
	// good for one use.
	refreshing map[string]*sync.Mutex
}

// pendingSignIn is a sign-in waiting for the browser's answer: on the
// loopback address, or pasted by the person (Complete) when their browser is
// not on the Runner's computer.
type pendingSignIn struct {
	cancel                 context.CancelFunc
	flow                   context.Context
	server                 Server
	auth                   authServer
	state, verifier        string
	redirect               string
	clientID, clientSecret string
	done                   chan error
}

// OpenSignIns loads the tokens kept at path (absent is none).
func OpenSignIns(path string) (*SignIns, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("absolute MCP token path required")
	}
	s := &SignIns{path: path, tokens: map[string]Token{}, pending: map[string]*pendingSignIn{}, failed: map[string]string{}, refreshing: map[string]*sync.Mutex{}, generation: map[string]uint64{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(data, &s.tokens); err != nil {
		return nil, fmt.Errorf("MCP sign-ins %s: %w", path, err)
	}
	return s, nil
}

// State is what the catalog shows of server s: SignedIn, SigningIn,
// NeedsSignIn, or "" for a server without OAuth; and why the last sign-in
// failed.
func (s *SignIns) State(server Server) (string, string) {
	if !server.OAuth {
		return "", ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending[server.Name] != nil {
		return SigningIn, ""
	}
	if t, ok := s.tokens[server.Name]; ok && t.usable(server.URL) {
		return SignedIn, ""
	}
	return NeedsSignIn, s.failed[server.Name]
}

// Forget removes the sign-in of server name, and stops one in progress.
func (s *SignIns) Forget(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.pending[name]; p != nil {
		p.cancel()
		delete(s.pending, name)
	}
	delete(s.failed, name)
	s.generation[name]++
	if _, ok := s.tokens[name]; !ok {
		return nil
	}
	delete(s.tokens, name)
	return s.writeLocked()
}

func (s *SignIns) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

// authServer is what the Runner needs of a server's authorization server.
type authServer struct {
	Authorize, Token, Register string
	Resource                   string
	Scopes                     []string
}

// Start begins the sign-in of server and answers the page the person opens.
// The flow finishes in the background when the browser comes back, or gives
// up after signInTimeout; State follows it.
func (s *SignIns) Start(ctx context.Context, server Server) (string, error) {
	if !server.OAuth || (server.Transport != "http" && server.Transport != "sse") {
		return "", errors.New("this MCP server does not sign in through the browser")
	}
	auth, err := s.discover(ctx, server.URL)
	if err != nil {
		return "", err
	}
	listen := s.Listen
	if listen == nil {
		listen = func() (net.Listener, error) { return net.Listen("tcp", "127.0.0.1:0") }
	}
	listener, err := listen()
	if err != nil {
		return "", err
	}
	redirect := "http://" + listener.Addr().String() + "/callback"
	clientID, clientSecret, err := s.register(ctx, auth.Register, redirect)
	if err != nil {
		listener.Close()
		return "", err
	}
	verifier, state := random(32), random(24)
	challenge := sha256.Sum256([]byte(verifier))
	q := url.Values{"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {redirect}, "state": {state},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"}}
	if auth.Resource != "" {
		q.Set("resource", auth.Resource)
	}
	if len(auth.Scopes) > 0 {
		q.Set("scope", strings.Join(auth.Scopes, " "))
	}
	page := auth.Authorize + "?" + q.Encode()
	if strings.Contains(auth.Authorize, "?") {
		page = auth.Authorize + "&" + q.Encode()
	}

	flow, cancel := context.WithTimeout(context.Background(), signInTimeout)
	mine := &pendingSignIn{cancel: cancel, flow: flow, server: server, auth: auth, state: state, verifier: verifier, redirect: redirect, clientID: clientID, clientSecret: clientSecret, done: make(chan error, 1)}
	s.mu.Lock()
	if old := s.pending[server.Name]; old != nil {
		old.cancel()
	}
	s.pending[server.Name] = mine
	delete(s.failed, server.Name)
	s.mu.Unlock()

	httpServer := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/callback" {
			http.NotFound(w, r)
			return
		}
		values := r.URL.Query()
		if values.Get("state") != state {
			http.Error(w, "This sign-in page is out of date. Start the sign-in again in Lazybox.", http.StatusBadRequest)
			return
		}
		err := s.finish(mine, values)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			fmt.Fprintf(w, "<!doctype html><title>Lazybox</title><p>The sign-in to %s did not finish: %s</p><p>Start it again in Lazybox.</p>", html.EscapeString(server.Name), html.EscapeString(err.Error()))
		} else {
			fmt.Fprintf(w, "<!doctype html><title>Lazybox</title><p>Lazybox is signed in to %s. Every agent can use it now; you can close this page.</p>", html.EscapeString(server.Name))
		}
	})}
	go httpServer.Serve(listener)
	go func() {
		var err error
		select {
		case err = <-mine.done:
		case <-flow.Done():
			if errors.Is(flow.Err(), context.DeadlineExceeded) {
				err = errors.New("the sign-in was not finished in the browser in time")
			}
		}
		shutdown, stop := context.WithTimeout(context.Background(), 2*time.Second)
		_ = httpServer.Shutdown(shutdown)
		stop()
		cancel()
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.pending[server.Name] != mine {
			return
		}
		delete(s.pending, server.Name)
		if err != nil {
			s.failed[server.Name] = err.Error()
		}
	}()
	return page, nil
}

// finish turns the browser's answer into a kept token, and ends the
// sign-in. The caller checked the answer's state.
func (s *SignIns) finish(p *pendingSignIn, values url.Values) error {
	var err error
	if problem := values.Get("error"); problem != "" {
		err = fmt.Errorf("%s refused the sign-in: %s", hostOf(p.server.URL), strings.TrimSpace(problem+" "+values.Get("error_description")))
	} else if values.Get("code") == "" {
		err = errors.New("the address has no sign-in code")
	} else {
		var t Token
		t, err = s.exchange(p.flow, p.auth.Token, url.Values{"grant_type": {"authorization_code"}, "code": {values.Get("code")}, "redirect_uri": {p.redirect}, "code_verifier": {p.verifier}}, p.clientID, p.clientSecret, p.auth.Resource)
		if err == nil {
			t.ClientID, t.ClientSecret, t.TokenURL, t.Resource, t.URL = p.clientID, p.clientSecret, p.auth.Token, p.auth.Resource, p.server.URL
			err = s.signedIn(p, t)
		}
	}
	select {
	case p.done <- err:
	default:
	}
	return err
}

// signedIn keeps the token of sign-in p, unless it was replaced or
// cancelled meanwhile: a new sign-in generation.
func (s *SignIns) signedIn(p *pendingSignIn, t Token) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending[p.server.Name] != p {
		return errors.New("this sign-in was replaced or cancelled; start it again")
	}
	s.generation[p.server.Name]++
	s.tokens[p.server.Name] = t
	delete(s.failed, p.server.Name)
	return s.writeLocked()
}

// Complete finishes the sign-in of server name with the address the
// person's browser ended on, pasted into Lazybox. The browser returns to
// the Runner's loopback address, which a browser on another computer (a
// phone, a remote desktop) cannot reach: its address bar still holds the
// answer.
func (s *SignIns) Complete(name, address string) error {
	s.mu.Lock()
	p := s.pending[name]
	s.mu.Unlock()
	if p == nil {
		return errors.New("no sign-in to " + name + " is waiting: start it again")
	}
	address = strings.TrimSpace(address)
	u, err := url.Parse(address)
	if err != nil {
		return errors.New("that is not the address of the sign-in page")
	}
	values := u.Query()
	if len(values) == 0 && !strings.Contains(address, "://") {
		values, _ = url.ParseQuery(strings.TrimPrefix(address, "?"))
	}
	if values.Get("state") != p.state {
		return errors.New("that address is from another sign-in: copy the address your browser ended on after this sign-in")
	}
	return s.finish(p, values)
}

// Header is the header an agent sends server with: a token valid now,
// refreshed when it expires soon. Nil when the server is not signed in.
func (s *SignIns) Header(ctx context.Context, server Server) (map[string]string, error) {
	if !server.OAuth {
		return nil, nil
	}
	s.mu.Lock()
	lock := s.refreshing[server.Name]
	if lock == nil {
		lock = &sync.Mutex{}
		s.refreshing[server.Name] = lock
	}
	s.mu.Unlock()
	lock.Lock()
	defer lock.Unlock()
	s.mu.Lock()
	t, ok := s.tokens[server.Name]
	generation := s.generation[server.Name]
	s.mu.Unlock()
	if !ok || !t.usable(server.URL) {
		return nil, nil
	}
	if !t.Expiry.IsZero() && time.Until(t.Expiry) < refreshMargin && t.RefreshToken != "" {
		next, err := s.exchange(ctx, t.TokenURL, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.RefreshToken}}, t.ClientID, t.ClientSecret, t.Resource)
		if err != nil {
			var refused *refusal
			if errors.As(err, &refused) {
				// The service no longer honours the sign-in: ask for a new one.
				// Only the sign-in it was asked under: a sign-out or a new
				// sign-in meanwhile is not undone.
				s.mu.Lock()
				if s.generation[server.Name] == generation {
					delete(s.tokens, server.Name)
					s.failed[server.Name] = "the sign-in expired; sign in again"
					_ = s.writeLocked()
				}
				s.mu.Unlock()
				return s.current(server), nil
			}
			return nil, err
		}
		if next.RefreshToken == "" {
			next.RefreshToken = t.RefreshToken
		}
		next.ClientID, next.ClientSecret, next.TokenURL, next.Resource, next.URL = t.ClientID, t.ClientSecret, t.TokenURL, t.Resource, t.URL
		s.mu.Lock()
		if s.generation[server.Name] != generation {
			// Signed out, or signed in again, while the refresh was asked:
			// that sign-in stands, and this token is dropped.
			s.mu.Unlock()
			return s.current(server), nil
		}
		s.tokens[server.Name] = next
		delete(s.failed, server.Name)
		err = s.writeLocked()
		s.mu.Unlock()
		if err != nil {
			return nil, err
		}
		t = next
	}
	if !t.Expiry.IsZero() && time.Now().After(t.Expiry) {
		return nil, nil
	}
	return map[string]string{"Authorization": "Bearer " + t.AccessToken}, nil
}

// current is the header of the sign-in kept now, without a refresh: nil
// when there is none or it has expired.
func (s *SignIns) current(server Server) map[string]string {
	s.mu.Lock()
	t, ok := s.tokens[server.Name]
	s.mu.Unlock()
	if !ok || !t.usable(server.URL) || (!t.Expiry.IsZero() && time.Now().After(t.Expiry)) {
		return nil
	}
	return map[string]string{"Authorization": "Bearer " + t.AccessToken}
}

func (s *SignIns) writeLocked() error {
	data, err := json.MarshalIndent(s.tokens, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".mcp-sign-ins-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err = tmp.Chmod(0600); err == nil {
		_, err = tmp.Write(append(data, '\n'))
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}

var resourceMetadata = regexp.MustCompile(`resource_metadata="([^"]+)"`)

// discover finds the authorization server of the MCP server at serverURL.
func (s *SignIns) discover(ctx context.Context, serverURL string) (authServer, error) {
	u, err := url.Parse(serverURL)
	if err != nil || u.Host == "" {
		return authServer{}, errors.New("invalid MCP server URL")
	}
	var candidates []string
	// The server says where its metadata is when it refuses an unsigned
	// request (MCP authorization, RFC 9728 section 5.1).
	body := []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"lazybox","version":"1"}}}`)
	if req, err := http.NewRequestWithContext(ctx, http.MethodPost, serverURL, bytes.NewReader(body)); err == nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if res, err := s.client().Do(req); err == nil {
			res.Body.Close()
			if m := resourceMetadata.FindStringSubmatch(res.Header.Get("WWW-Authenticate")); m != nil {
				candidates = append(candidates, m[1])
			}
		}
	}
	path := strings.TrimSuffix(u.Path, "/")
	origin := u.Scheme + "://" + u.Host
	if path != "" {
		candidates = append(candidates, origin+"/.well-known/oauth-protected-resource"+path)
	}
	candidates = append(candidates, origin+"/.well-known/oauth-protected-resource")
	var prm struct {
		Resource string   `json:"resource"`
		Servers  []string `json:"authorization_servers"`
		Scopes   []string `json:"scopes_supported"`
	}
	issuer := origin
	for _, c := range candidates {
		if s.getJSON(ctx, c, &prm) == nil && len(prm.Servers) > 0 {
			issuer = prm.Servers[0]
			break
		}
	}
	auth, err := s.serverMetadata(ctx, issuer)
	if err != nil {
		return authServer{}, err
	}
	auth.Resource, auth.Scopes = prm.Resource, prm.Scopes
	if auth.Resource == "" {
		auth.Resource = serverURL
	}
	if auth.Register == "" {
		return authServer{}, fmt.Errorf("%s does not let an app register itself to sign in (OAuth dynamic client registration). Give the server a token header instead, or use it as a claude.ai connector", hostOf(serverURL))
	}
	return auth, nil
}

// serverMetadata reads an authorization server's metadata (RFC 8414, then
// OpenID Connect discovery). A server without any keeps the endpoints the
// MCP specification of 2025-03-26 defaults to.
func (s *SignIns) serverMetadata(ctx context.Context, issuer string) (authServer, error) {
	u, err := url.Parse(issuer)
	if err != nil || u.Host == "" {
		return authServer{}, errors.New("invalid authorization server")
	}
	origin, path := u.Scheme+"://"+u.Host, strings.TrimSuffix(u.Path, "/")
	candidates := []string{origin + "/.well-known/oauth-authorization-server" + path, origin + "/.well-known/openid-configuration" + path}
	if path != "" {
		candidates = append(candidates, origin+path+"/.well-known/openid-configuration")
	}
	var meta struct {
		Authorize string   `json:"authorization_endpoint"`
		Token     string   `json:"token_endpoint"`
		Register  string   `json:"registration_endpoint"`
		Methods   []string `json:"code_challenge_methods_supported"`
	}
	for _, c := range candidates {
		if s.getJSON(ctx, c, &meta) == nil && meta.Authorize != "" && meta.Token != "" {
			if len(meta.Methods) > 0 && !contains(meta.Methods, "S256") {
				return authServer{}, errors.New("the authorization server does not support PKCE with S256")
			}
			return authServer{Authorize: meta.Authorize, Token: meta.Token, Register: meta.Register}, nil
		}
	}
	return authServer{Authorize: origin + "/authorize", Token: origin + "/token", Register: origin + "/register"}, nil
}

// register makes the Runner a public client of the authorization server,
// answering at redirect.
func (s *SignIns) register(ctx context.Context, endpoint, redirect string) (string, string, error) {
	body, _ := json.Marshal(map[string]any{
		"client_name": "Lazybox", "redirect_uris": []string{redirect},
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"},
		"token_endpoint_auth_method": "none",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := s.client().Do(req)
	if err != nil {
		return "", "", fmt.Errorf("registering Lazybox with %s: %w", hostOf(endpoint), err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var client struct {
		ID     string `json:"client_id"`
		Secret string `json:"client_secret"`
	}
	if res.StatusCode/100 != 2 || json.Unmarshal(data, &client) != nil || client.ID == "" {
		return "", "", fmt.Errorf("%s refused to register Lazybox (%s)", hostOf(endpoint), res.Status)
	}
	return client.ID, client.Secret, nil
}

// refusal is the authorization server refusing a grant (RFC 6749 5.2).
type refusal struct{ code, description string }

func (r *refusal) Error() string {
	return strings.TrimSpace("the service refused: " + r.code + " " + r.description)
}

// exchange asks the token endpoint for a token.
func (s *SignIns) exchange(ctx context.Context, endpoint string, form url.Values, clientID, clientSecret, resource string) (Token, error) {
	form.Set("client_id", clientID)
	if resource != "" {
		form.Set("resource", resource)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return Token{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if clientSecret != "" {
		req.SetBasicAuth(url.QueryEscape(clientID), url.QueryEscape(clientSecret))
	}
	res, err := s.client().Do(req)
	if err != nil {
		return Token{}, err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var answer struct {
		Access      string          `json:"access_token"`
		Refresh     string          `json:"refresh_token"`
		ExpiresIn   json.RawMessage `json:"expires_in"`
		Error       string          `json:"error"`
		Description string          `json:"error_description"`
	}
	_ = json.Unmarshal(data, &answer)
	if answer.Error != "" && res.StatusCode/100 == 4 {
		return Token{}, &refusal{code: answer.Error, description: answer.Description}
	}
	if res.StatusCode/100 != 2 || answer.Access == "" {
		return Token{}, fmt.Errorf("the token endpoint answered %s", res.Status)
	}
	t := Token{AccessToken: answer.Access, RefreshToken: answer.Refresh}
	var seconds float64
	if json.Unmarshal(answer.ExpiresIn, &seconds) != nil {
		var text string
		if json.Unmarshal(answer.ExpiresIn, &text) == nil {
			fmt.Sscan(text, &seconds)
		}
	}
	if seconds > 0 {
		t.Expiry = time.Now().Add(time.Duration(seconds) * time.Second)
	}
	return t, nil
}

func (s *SignIns) getJSON(ctx context.Context, target string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	res, err := s.client().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New(res.Status)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(into)
}

// URLFingerprint names a server's URL to an agent's headers helper: the
// first 16 hex digits of its SHA-256. The Runner gives headers only while
// the server still has the URL the agent started with.
func URLFingerprint(serverURL string) string {
	sum := sha256.Sum256([]byte(serverURL))
	return fmt.Sprintf("%x", sum[:8])
}

func random(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return "the server"
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
