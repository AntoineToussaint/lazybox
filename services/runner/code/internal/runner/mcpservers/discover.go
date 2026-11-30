package mcpservers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// Where a server was found.
const (
	SourceClaude  = "claude"
	SourceCodex   = "codex"
	SourceProject = "project"
)

// Found is an MCP server one of the person's tools is configured with, which
// Lazybox does not manage: it can be imported into the Registry.
type Found struct {
	Server Server
	// Source is SourceClaude, SourceCodex or SourceProject (.mcp.json).
	Source string
	// File is the configuration file it was read from.
	File string
	// Project is the directory it is configured for; empty for every project.
	Project string
	// Note says what of the definition Lazybox cannot carry over.
	Note string
}

// Key names the found server for Import.
func (f Found) Key() string {
	return strings.Join([]string{f.Source, f.File, f.Project, f.Server.Name}, "\x1f")
}

// maxConfig bounds a configuration file read for discovery, and maxFound
// what one discovery answers.
const (
	maxConfig = 16 << 20
	maxFound  = 512
)

// Discover reads the MCP servers of the person's own Claude Code and Codex
// configuration, and of the .mcp.json of each project Claude Code has been
// used in. env is the environment that locates the configuration (os.Getenv). A file that is
// missing or unreadable contributes nothing; a definition Lazybox could not
// run is skipped.
func Discover(env func(string) string) []Found {
	found := []Found{}
	home := env("HOME")
	claudeFile := ""
	if dir := env("CLAUDE_CONFIG_DIR"); dir != "" {
		claudeFile = filepath.Join(dir, ".claude.json")
	} else if home != "" {
		claudeFile = filepath.Join(home, ".claude.json")
	}
	seen := map[string]bool{}
	directories := []string{}
	// What Claude Code recorded of each project's .mcp.json servers: the ones
	// the person approved there, and the ones they rejected.
	approved, rejected := map[string]map[string]bool{}, map[string]map[string]bool{}
	addDirectory := func(dir string) {
		if dir = filepath.Clean(dir); filepath.IsAbs(dir) && !seen[dir] {
			seen[dir] = true
			directories = append(directories, dir)
		}
	}
	if claudeFile != "" {
		var config struct {
			Servers  map[string]json.RawMessage `json:"mcpServers"`
			Projects map[string]struct {
				Servers  map[string]json.RawMessage `json:"mcpServers"`
				Approved []string                   `json:"enabledMcpjsonServers"`
				Rejected []string                   `json:"disabledMcpjsonServers"`
			} `json:"projects"`
		}
		if readJSON(claudeFile, &config) {
			found = append(found, claudeServers(config.Servers, SourceClaude, claudeFile, "")...)
			paths := make([]string, 0, len(config.Projects))
			for path := range config.Projects {
				paths = append(paths, path)
			}
			sort.Strings(paths)
			for _, path := range paths {
				found = append(found, claudeServers(config.Projects[path].Servers, SourceClaude, claudeFile, path)...)
				addDirectory(path)
				approved[filepath.Clean(path)], rejected[filepath.Clean(path)] = nameSet(config.Projects[path].Approved), nameSet(config.Projects[path].Rejected)
			}
		}
	}
	codexFile := ""
	if dir := env("CODEX_HOME"); dir != "" {
		codexFile = filepath.Join(dir, "config.toml")
	} else if home != "" {
		codexFile = filepath.Join(home, ".codex", "config.toml")
	}
	if codexFile != "" {
		found = append(found, codexServers(codexFile)...)
	}
	for _, dir := range directories {
		file := filepath.Join(dir, ".mcp.json")
		var config struct {
			Servers map[string]json.RawMessage `json:"mcpServers"`
		}
		if readJSON(file, &config) {
			// A project's .mcp.json comes with the repository, not from the
			// person: one they rejected in Claude Code is not offered, and one
			// they have not approved there says so.
			for _, f := range claudeServers(config.Servers, SourceProject, file, dir) {
				if rejected[dir][f.Server.Name] {
					continue
				}
				if !approved[dir][f.Server.Name] {
					f.Note = joinNotes("It comes with this project and you have not approved it in Claude Code: read its command before adding it.", f.Note)
				}
				found = append(found, f)
			}
		}
	}
	if len(found) > maxFound {
		found = found[:maxFound]
	}
	return found
}

func readBounded(path string) ([]byte, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxConfig {
		return nil, false
	}
	data, err := os.ReadFile(path)
	return data, err == nil
}

func readJSON(path string, into any) bool {
	data, ok := readBounded(path)
	return ok && json.Unmarshal(data, into) == nil
}

// claudeServers reads an mcpServers object as Claude Code writes it (also
// the .mcp.json format): {type?, command, args, env} or {type, url, headers}.
func claudeServers(raw map[string]json.RawMessage, source, file, project string) []Found {
	out := []Found{}
	for _, name := range rawNames(raw) {
		var c struct {
			Type    string            `json:"type"`
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
			OAuth   json.RawMessage   `json:"oauth"`
		}
		if json.Unmarshal(raw[name], &c) != nil {
			continue
		}
		s := Server{Name: name, Transport: c.Type}
		switch {
		case c.Type == agent.MCPHTTP || c.Type == agent.MCPSSE:
			s.URL, s.Headers = c.URL, c.Headers
		case c.Type == "" || c.Type == agent.MCPStdio:
			if c.Command == "" && c.URL != "" {
				s.Transport, s.URL, s.Headers = agent.MCPHTTP, c.URL, c.Headers
				break
			}
			s.Transport, s.Command, s.Args, s.Env = agent.MCPStdio, c.Command, c.Args, c.Env
		default:
			continue
		}
		note := ""
		if len(c.OAuth) > 0 && string(c.OAuth) != "null" {
			note = "Its OAuth client settings are not carried over."
		}
		// Claude Code fills ${VAR} and ${VAR:-default} in from its environment; Lazybox passes the text as written.
		if refs := variableReferences(s); len(refs) > 0 {
			note = joinNotes(note, "It refers to "+strings.Join(refs, ", ")+", which Claude Code fills in from its environment and Lazybox does not: edit it after adding it.")
		}
		if project != "" && s.Transport == agent.MCPStdio && relativeCommand(s) {
			note = joinNotes(note, "Its command is relative to "+project+": it will not start in another workspace.")
		}
		out = appendFound(out, Found{Server: s, Source: source, File: file, Project: project, Note: note})
	}
	return out
}

// codexServers reads [mcp_servers.<name>] of a Codex config.toml.
func codexServers(file string) []Found {
	data, ok := readBounded(file)
	if !ok {
		return nil
	}
	var config struct {
		Servers map[string]struct {
			Command        string            `toml:"command"`
			Args           []string          `toml:"args"`
			Env            map[string]string `toml:"env"`
			URL            string            `toml:"url"`
			Headers        map[string]string `toml:"http_headers"`
			BearerTokenEnv string            `toml:"bearer_token_env_var"`
			EnvHeaders     map[string]string `toml:"env_http_headers"`
			EnvVars        any               `toml:"env_vars"`
			Cwd            string            `toml:"cwd"`
			Enabled        *bool             `toml:"enabled"`
		} `toml:"mcp_servers"`
	}
	if toml.Unmarshal(data, &config) != nil {
		return nil
	}
	names := make([]string, 0, len(config.Servers))
	for name := range config.Servers {
		names = append(names, name)
	}
	sort.Strings(names)
	out := []Found{}
	for _, name := range names {
		c := config.Servers[name]
		s := Server{Name: name, Transport: agent.MCPStdio, Command: c.Command, Args: c.Args, Env: c.Env, Disabled: c.Enabled != nil && !*c.Enabled}
		if c.Command == "" {
			s = Server{Name: name, Transport: agent.MCPHTTP, URL: c.URL, Headers: c.Headers, Disabled: s.Disabled}
		}
		note := ""
		if c.BearerTokenEnv != "" || len(c.EnvHeaders) > 0 {
			note = "It reads a token from the environment (" + strings.Join(environmentNames(c.BearerTokenEnv, c.EnvHeaders), ", ") + "): add it as a header after importing."
		}
		if c.EnvVars != nil {
			note = joinNotes(note, "The environment variables Codex passes on to it (env_vars) are not carried over: add the ones it needs.")
		}
		if c.Cwd != "" {
			note = joinNotes(note, "Codex starts it in "+c.Cwd+"; Lazybox starts it in the workspace.")
		}
		out = appendFound(out, Found{Server: s, Source: SourceCodex, File: file, Note: note})
	}
	return out
}

// environmentNames are the variables a Codex server takes its bearer token
// and headers from, sorted.
func environmentNames(bearer string, headers map[string]string) []string {
	seen := map[string]string{}
	if bearer != "" {
		seen[bearer] = ""
	}
	for _, name := range headers {
		seen[name] = ""
	}
	return Names(seen)
}

// appendFound keeps a definition Lazybox could run, under a name it accepts.
func appendFound(out []Found, f Found) []Found {
	if f.Server.Validate() != nil {
		return out
	}
	return append(out, f)
}

func rawNames(raw map[string]json.RawMessage) []string {
	names := make([]string, 0, len(raw))
	for name := range raw {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func nameSet(names []string) map[string]bool {
	out := map[string]bool{}
	for _, name := range names {
		out[name] = true
	}
	return out
}

func joinNotes(notes ...string) string {
	kept := []string{}
	for _, note := range notes {
		if note != "" {
			kept = append(kept, note)
		}
	}
	return strings.Join(kept, " ")
}

var variableReference = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*(:-[^}]*)?\}`)

// variableReferences are the ${VAR} references a definition carries, by
// variable ("${GITHUB_TOKEN}"), sorted. A default (":-…") is left out: it
// may be a credential.
func variableReferences(s Server) []string {
	texts := append([]string{s.Command, s.URL}, s.Args...)
	for _, value := range s.Env {
		texts = append(texts, value)
	}
	for _, value := range s.Headers {
		texts = append(texts, value)
	}
	seen := map[string]string{}
	for _, text := range texts {
		for _, ref := range variableReference.FindAllString(text, -1) {
			name := strings.TrimSuffix(strings.TrimPrefix(ref, "${"), "}")
			if at := strings.Index(name, ":-"); at >= 0 {
				name = name[:at]
			}
			seen["${"+name+"}"] = ""
		}
	}
	return Names(seen)
}

// relativeCommand reports a command, or an argument that reads as a path,
// that only resolves from the project's own directory.
func relativeCommand(s Server) bool {
	for _, part := range append([]string{s.Command}, s.Args...) {
		if strings.HasPrefix(part, "./") || strings.HasPrefix(part, "../") {
			return true
		}
	}
	return strings.Contains(s.Command, "/") && !filepath.IsAbs(s.Command)
}
