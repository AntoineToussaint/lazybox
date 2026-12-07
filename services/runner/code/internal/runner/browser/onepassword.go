package browser

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var loginItemID = regexp.MustCompile("^[a-z0-9]{26}$")

type fillRequest struct{ Item, Origin, Field string }

func matchingLogin(raw []byte, req fillRequest) (string, error) {
	var item struct {
		ID, Category string
		URLs         []struct{ Href string }
		Fields       []struct{ Purpose, Value string }
	}
	if json.Unmarshal(raw, &item) != nil || item.ID != req.Item || item.Category != "LOGIN" {
		return "", errors.New("select a 1Password Login item")
	}
	matches := false
	for _, site := range item.URLs {
		u, err := url.Parse(site.Href)
		if err == nil && u.Scheme == "https" && u.User == nil && Origin(u) == req.Origin {
			matches = true
			break
		}
	}
	if !matches {
		return "", errors.New("the Login item has no saved website matching this HTTPS origin")
	}
	for _, f := range item.Fields {
		if strings.EqualFold(f.Purpose, req.Field) && f.Value != "" {
			return f.Value, nil
		}
	}
	return "", errors.New("this field is empty in the selected Login item")
}

// FillLogin handles only the owner's explicit request. Item contents stay on
// the Runner and are never included in a state, action log, or CLI diagnostic.
func (m *Manager) FillLogin(ctx context.Context, conversation, request string, enabled func() bool) (State, error) {
	if !enabled() {
		return State{}, errors.New("login fill requires an enabled extension with the approved fill:login grant")
	}
	var req fillRequest
	if json.Unmarshal([]byte(request), &req) != nil || !loginItemID.MatchString(req.Item) || (req.Field != "username" && req.Field != "password") {
		return State{}, errors.New("choose a login field and enter its 26-character item ID")
	}
	m.mu.Lock()
	b := m.browsers[conversation]
	if b == nil || !b.opened || b.controller != "person" || b.fillingLogin || m.proc == nil || b.page.Origin != req.Origin || !strings.HasPrefix(req.Origin, "https://") {
		m.mu.Unlock()
		return State{}, errors.New("take over the matching HTTPS page first")
	}
	lease, process := b.changed, m.proc
	m.mu.Unlock()
	approval := m.ask(ctx, b, Request{Kind: "login_fill", URL: req.Origin, Origin: req.Origin,
		Reason: "Read the " + req.Field + " from 1Password item " + req.Item + " and fill it on this site."})
	if !approval.allow || ctx.Err() != nil {
		return State{}, errors.New("1Password access was not approved")
	}
	m.mu.Lock()
	current := b.opened && b.controller == "person" && b.changed == lease && b.page.Origin == req.Origin && m.proc == process
	m.mu.Unlock()
	if !current || !enabled() {
		return State{}, errors.New("browser or extension changed; request a new approval")
	}
	path, err := exec.LookPath("op")
	if err != nil {
		return State{}, errors.New("install the 1Password CLI on the Runner and enable desktop app integration")
	}
	call, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(call, path, "item", "get", req.Item, "--format", "json")
	// Only the user's desktop sign-in may authorize access. Do not inherit
	// service-account tokens, Connect credentials, or session tokens.
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "OP_") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	raw, err := cmd.Output()
	if err != nil {
		return State{}, errors.New("1Password could not open this item; check the item ID and approve access in the desktop app")
	}
	value, err := matchingLogin(raw, req)
	if err != nil {
		return State{}, err
	}
	if !enabled() {
		return State{}, errors.New("login-fill access was disabled")
	}
	m.mu.Lock()
	if !b.opened || b.controller != "person" || b.changed != lease || b.page.Origin != req.Origin || m.proc != process || b.fillingLogin {
		m.mu.Unlock()
		return State{}, errors.New("browser changed; select the field again")
	}
	b.fillingLogin = true
	m.mu.Unlock()
	defer func() { m.mu.Lock(); b.fillingLogin = false; m.mu.Unlock() }()
	_, err = process.Call(call, "fill_login", map[string]string{"browser": conversation, "origin": req.Origin, "field": req.Field, "value": value})
	if err != nil {
		return State{}, errors.New("focus a matching login field on the current HTTPS page and try again")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stateLocked(b), nil
}
