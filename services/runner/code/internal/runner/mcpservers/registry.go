package mcpservers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// Server is one MCP server the person keeps in Lazybox.
type Server struct {
	// Name is what the agent calls it: its tools are mcp__<name>__<tool>.
	Name string `json:"name"`
	// Transport is agent.MCPStdio, agent.MCPHTTP or agent.MCPSSE.
	Transport string            `json:"transport"`
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	URL       string            `json:"url,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	// Agents are the providers whose agents are given the server ("claude",
	// "codex", "acp:gemini"…). Empty: every agent.
	Agents []string `json:"agents,omitempty"`
	// Disabled keeps the server without giving it to new agents.
	Disabled bool `json:"disabled,omitempty"`
	// OAuth: a remote server that signs in through the browser. The Runner
	// signs in once and gives every agent a fresh token (SignIns).
	OAuth bool `json:"oauth,omitempty"`
	// Preset is the catalog entry it was added from (Presets); empty when
	// entered by hand.
	Preset string `json:"preset,omitempty"`
}

// Limits of one server and of the registry. They bound a request, not a
// reasonable configuration.
const (
	MaxServers = 64
	maxArgs    = 64
	maxPairs   = 64
	maxValue   = 8192
)

var (
	namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	// agentPattern is a provider name: "claude", "codex" or an ACP agent's.
	agentPattern = regexp.MustCompile(`^(claude|codex|acp:[a-z0-9][a-z0-9-]{0,63})$`)
	// envPattern is a name a shell could export.
	envPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// headerPattern is an HTTP field name (RFC 9110 token).
	headerPattern = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")
)

// Reserved reports whether name belongs to a server Lazybox itself gives its
// agents (managed commands, the agent browser, its settings).
func Reserved(name string) bool {
	return strings.HasPrefix(strings.ToLower(name), "lazybox")
}

// Validate checks a server the person entered or imported.
func (s Server) Validate() error {
	if !namePattern.MatchString(s.Name) {
		return errors.New("an MCP server's name is letters, digits, dashes and underscores, 64 at most")
	}
	if Reserved(s.Name) {
		return fmt.Errorf("%q is a name Lazybox keeps for its own tools", s.Name)
	}
	for _, provider := range s.Agents {
		if !agentPattern.MatchString(provider) {
			return fmt.Errorf("%q is not an agent", provider)
		}
	}
	if len(s.Args) > maxArgs || len(s.Env) > maxPairs || len(s.Headers) > maxPairs || len(s.Agents) > maxPairs {
		return errors.New("too many arguments, environment variables or headers")
	}
	switch s.Transport {
	case agent.MCPStdio:
		if strings.TrimSpace(s.Command) == "" || strings.ContainsAny(s.Command, "\x00\r\n") || len(s.Command) > maxValue {
			return errors.New("a local MCP server needs the command that starts it")
		}
		if s.URL != "" || len(s.Headers) > 0 {
			return errors.New("a local MCP server has no URL or headers")
		}
	case agent.MCPHTTP, agent.MCPSSE:
		u, err := url.Parse(s.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(s.URL) > maxValue {
			return errors.New("a remote MCP server needs an http:// or https:// URL")
		}
		if s.Command != "" || len(s.Args) > 0 || len(s.Env) > 0 {
			return errors.New("a remote MCP server has no command, arguments or environment")
		}
		if s.OAuth && s.Headers["Authorization"] != "" {
			return errors.New("a server that signs in through the browser takes no Authorization header")
		}
	default:
		return errors.New("an MCP server is local (stdio) or remote (http, sse)")
	}
	if s.OAuth && s.Transport == agent.MCPStdio {
		return errors.New("only a remote MCP server signs in through the browser")
	}
	for _, arg := range s.Args {
		if strings.ContainsRune(arg, 0) || len(arg) > maxValue {
			return errors.New("invalid argument")
		}
	}
	for name, value := range s.Env {
		if !envPattern.MatchString(name) || strings.ContainsRune(value, 0) || len(value) > maxValue {
			return fmt.Errorf("invalid environment variable %q", name)
		}
	}
	for name, value := range s.Headers {
		if !headerPattern.MatchString(name) || strings.ContainsAny(value, "\x00\r\n") || len(value) > maxValue {
			return fmt.Errorf("invalid header %q", name)
		}
	}
	return nil
}

// Agent is the server as an agent is given it.
func (s Server) Agent() agent.MCPServer {
	c := s.clone()
	return agent.MCPServer{Name: c.Name, Transport: c.Transport, Command: c.Command, Args: c.Args, Env: c.Env, URL: c.URL, Headers: c.Headers}
}

func (s Server) clone() Server {
	s.Args = append([]string(nil), s.Args...)
	s.Agents = append([]string(nil), s.Agents...)
	s.Env, s.Headers = copyPairs(s.Env), copyPairs(s.Headers)
	return s
}

func copyPairs(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// Names are the sorted keys of an environment or header map.
func Names(pairs map[string]string) []string {
	out := make([]string, 0, len(pairs))
	for name := range pairs {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Registry is the person's MCP servers, kept in an owner-only file:
// environment and header values are credentials.
type Registry struct {
	path    string
	mu      sync.Mutex
	servers []Server
}

type registryFile struct {
	Servers []Server `json:"servers"`
}

// Open loads the registry at path (absent is empty).
func Open(path string) (*Registry, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("absolute MCP server registry path required")
	}
	r := &Registry{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return nil, err
	}
	var file registryFile
	if err = json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("MCP server registry %s: %w", path, err)
	}
	for _, s := range file.Servers {
		if s.Validate() == nil {
			r.servers = append(r.servers, s)
		}
	}
	return r, nil
}

// Servers is every server, by name. The maps and slices are copies.
func (r *Registry) Servers() []Server {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Server, 0, len(r.servers))
	for _, s := range r.servers {
		out = append(out, s.clone())
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		return a < b || (a == b && out[i].Name < out[j].Name)
	})
	return out
}

// For reports whether an agent of provider is given the server: it is on,
// and it is for every agent or names this one.
func (s Server) For(provider string) bool {
	if s.Disabled {
		return false
	}
	for _, name := range s.Agents {
		if name == provider {
			return true
		}
	}
	return len(s.Agents) == 0
}

// EnabledFor are the servers a new agent of provider is given.
func (r *Registry) EnabledFor(provider string) []agent.MCPServer {
	out := []agent.MCPServer{}
	for _, s := range r.Servers() {
		if s.For(provider) {
			out = append(out, s.Agent())
		}
	}
	return out
}

// Save adds the server or replaces the one of its name. An environment or
// header value left empty keeps the one saved before under that name, so a
// client that never sees the values can still edit the rest.
func (r *Registry) Save(s Server) (Server, error) {
	s = s.clone()
	s.Name, s.Command, s.URL = strings.TrimSpace(s.Name), strings.TrimSpace(s.Command), strings.TrimSpace(s.URL)
	if s.Transport == "" {
		s.Transport = agent.MCPStdio
	}
	s.Agents = uniqueSorted(s.Agents)
	r.mu.Lock()
	defer r.mu.Unlock()
	next := make([]Server, 0, len(r.servers)+1)
	for _, old := range r.servers {
		if old.Name != s.Name {
			next = append(next, old)
			continue
		}
		keep(s.Env, old.Env)
		keep(s.Headers, old.Headers)
		if s.Preset == "" {
			s.Preset = old.Preset
		}
	}
	s.Env, s.Headers = withoutEmpty(s.Env), withoutEmpty(s.Headers)
	if err := s.Validate(); err != nil {
		return Server{}, err
	}
	for _, old := range next {
		if strings.EqualFold(old.Name, s.Name) {
			return Server{}, fmt.Errorf("an MCP server is already named %q", old.Name)
		}
	}
	if len(next) >= MaxServers {
		return Server{}, fmt.Errorf("Lazybox keeps %d MCP servers at most", MaxServers)
	}
	next = append(next, s)
	if err := r.write(next); err != nil {
		return Server{}, err
	}
	r.servers = next
	return s.clone(), nil
}

func keep(pairs, old map[string]string) {
	for name, value := range pairs {
		if value == "" {
			pairs[name] = old[name]
		}
	}
}

func withoutEmpty(pairs map[string]string) map[string]string {
	for name, value := range pairs {
		if value == "" {
			delete(pairs, name)
		}
	}
	if len(pairs) == 0 {
		return nil
	}
	return pairs
}

// Remove deletes server name; os.ErrNotExist when there is none.
func (r *Registry) Remove(name string) error {
	return r.change(name, func(*Server) bool { return false })
}

// SetDisabled turns server name off or on for new agents.
func (r *Registry) SetDisabled(name string, disabled bool) error {
	return r.change(name, func(s *Server) bool { s.Disabled = disabled; return true })
}

// change rewrites the registry with server name edited, or without it when
// edit answers false.
func (r *Registry) change(name string, edit func(*Server) bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := make([]Server, 0, len(r.servers))
	found := false
	for _, s := range r.servers {
		if s.Name == name {
			found = true
			if !edit(&s) {
				continue
			}
		}
		next = append(next, s)
	}
	if !found {
		return os.ErrNotExist
	}
	if err := r.write(next); err != nil {
		return err
	}
	r.servers = next
	return nil
}

func (r *Registry) write(servers []Server) error {
	data, err := json.MarshalIndent(registryFile{Servers: servers}, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(r.path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(r.path), ".mcp-servers-*")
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
	return os.Rename(tmp.Name(), r.path)
}

func uniqueSorted(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	if len(out) == 0 {
		return nil
	}
	return out
}
