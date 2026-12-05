package claude

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/adapters/jsonl"
)

// AccountClient delegates OAuth, callback validation and credential storage to
// Claude Code. BROWSER hands its native URL to the client; we do not construct
// OAuth requests, exchange codes or read credentials from the system Keychain.
type AccountClient struct {
	ctx                   context.Context
	cancel                context.CancelFunc
	binary, home, scratch string
	env                   []string
	mu                    sync.Mutex
	command               *exec.Cmd
	// stopCommand stops the background sign-in only (MoveLoginToTerminal).
	stopCommand context.CancelFunc
	// done closes when the background process has exited; finished when the
	// sign-in has ended, in that process or in the terminal it moved to.
	done, finished chan struct{}
	moving         bool
	terminal       accounts.LoginProcess
	// commandErr is how the background process exited; err how the sign-in did.
	commandErr, err error
	suggested       string
	closeOnce       sync.Once
}

func OpenAccount(ctx context.Context, binary string, env []string, home string) (*AccountClient, error) {
	if binary == "" {
		binary = "claude"
	}
	if !filepath.IsAbs(home) {
		return nil, errors.New("private Claude directory required")
	}
	scratch, err := os.MkdirTemp(home, ".login-")
	if err != nil {
		return nil, err
	}
	// The native CLI invokes BROWSER with the browser URL (localhost callback),
	// whereas stdout contains a different URL for manually pasting an auth code.
	helper := filepath.Join(scratch, "browser")
	if err = os.WriteFile(helper, []byte("#!/bin/sh\numask 077\nprintf '%s' \"$1\" > \"$LAZYBOX_LOGIN_URL_FILE\"\n"), 0700); err != nil {
		os.RemoveAll(scratch)
		return nil, err
	}
	filtered := []string{}
	for _, value := range env {
		key, _, _ := strings.Cut(value, "=")
		if key != "BROWSER" && key != "LAZYBOX_LOGIN_URL_FILE" && key != "DISABLE_LOGIN_COMMAND" {
			filtered = append(filtered, value)
		}
	}
	// Claude invokes BROWSER as an executable path, including paths with spaces.
	browser := helper
	filtered = append(filtered, "BROWSER="+browser, "LAZYBOX_LOGIN_URL_FILE="+filepath.Join(scratch, "url"))
	life, cancel := context.WithCancel(ctx)
	return &AccountClient{ctx: life, cancel: cancel, binary: binary, home: home, scratch: scratch, env: filtered}, nil
}

// SuggestEmail fills in the address on Claude's sign-in page; call it before Login.
func (a *AccountClient) SuggestEmail(email string) { a.suggested = email }

// CancelLogin stops the sign-in process; once it returns, it saves nothing more.
func (a *AccountClient) CancelLogin(ctx context.Context, _ string) error {
	a.cancel()
	a.mu.Lock()
	finished, terminal := a.finished, a.terminal
	a.mu.Unlock()
	if terminal != nil {
		_ = terminal.Stop()
	}
	if finished == nil {
		return nil
	}
	select {
	case <-finished:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// SignedInAccount is the account Claude says this private directory is signed
// in to now, from a fresh process.
func (a *AccountClient) SignedInAccount(ctx context.Context) (string, bool, error) {
	cmd := exec.CommandContext(ctx, a.binary, "auth", "status")
	cmd.Env = a.env
	cmd.Dir = a.home
	// Signed out, Claude prints its status and exits non-zero.
	output, _ := cmd.Output()
	var status struct {
		LoggedIn bool
		Email    string
	}
	if json.Unmarshal(output, &status) != nil {
		return "", false, errors.New("Claude could not report its account")
	}
	if !status.LoggedIn {
		return "", false, nil
	}
	return strings.TrimSpace(status.Email), true, nil
}

// SignOut signs this private directory out with Claude's own command. Claude
// can remove the login and still fail, when its server does not confirm the
// token's revocation, so what is left decides, not how the command exits.
func (a *AccountClient) SignOut(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, a.binary, "auth", "logout")
	for _, value := range a.env {
		if !strings.HasPrefix(value, "DISABLE_LOGOUT_COMMAND=") {
			cmd.Env = append(cmd.Env, value)
		}
	}
	cmd.Dir = a.home
	_ = cmd.Run()
	_, signedIn, err := a.SignedInAccount(ctx)
	if err == nil && signedIn {
		err = errors.New("Claude could not sign out")
	}
	return err
}

// Login starts Claude's browser sign-in; Claude has no device-code sign-in.
func (a *AccountClient) Login(ctx context.Context, method string) (accounts.Login, error) {
	if method != "" && method != accounts.BrowserSignIn {
		return accounts.Login{}, errors.New("Claude signs in only in the browser")
	}
	a.mu.Lock()
	if a.command != nil || a.ctx.Err() != nil {
		a.mu.Unlock()
		return accounts.Login{}, errors.New("login already started or closed")
	}
	life, stop := context.WithCancel(a.ctx)
	cmd := exec.CommandContext(life, a.binary, a.loginArgs()...)
	cmd.Env = a.env
	cmd.Dir = a.home
	stdin, err := cmd.StdinPipe()
	if err != nil {
		stop()
		a.mu.Unlock()
		return accounts.Login{}, err
	}
	if err = cmd.Start(); err != nil {
		stop()
		stdin.Close()
		a.mu.Unlock()
		return accounts.Login{}, errors.New("Claude login could not start")
	}
	a.command, a.stopCommand = cmd, stop
	a.done, a.finished = make(chan struct{}), make(chan struct{})
	done, finished := a.done, a.finished
	go func() {
		err := cmd.Wait()
		stdin.Close()
		a.mu.Lock()
		a.commandErr = err
		// Stopped to move to a terminal: the sign-in goes on there.
		if !a.moving {
			a.err = err
			close(finished)
		}
		a.mu.Unlock()
		close(done)
	}()
	a.mu.Unlock()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	deadline, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for {
		if data, err := os.ReadFile(filepath.Join(a.scratch, "url")); err == nil && len(data) > 0 {
			uri, err := url.Parse(string(data))
			if err != nil || uri.Scheme != "https" || uri.User != nil || uri.Port() != "" || (uri.Hostname() != "claude.com" && uri.Hostname() != "claude.ai") {
				return accounts.Login{}, errors.New("Claude returned an unsupported sign-in URL")
			}
			callback, err := url.Parse(uri.Query().Get("redirect_uri"))
			if err != nil || callback.Scheme != "http" || (callback.Hostname() != "localhost" && callback.Hostname() != "127.0.0.1") || callback.Port() == "" {
				return accounts.Login{}, errors.New("Claude did not provide its local callback")
			}
			os.Remove(filepath.Join(a.scratch, "url"))
			return accounts.Login{ID: "claude-native", URL: uri.String()}, nil
		}
		select {
		case <-deadline.Done():
			return accounts.Login{}, deadline.Err()
		case <-a.ctx.Done():
			return accounts.Login{}, a.ctx.Err()
		case <-done:
			return accounts.Login{}, errors.New("Claude exited before sign-in was ready")
		case <-ticker.C:
		}
	}
}

// ErrSignedIn: the browser sign-in completed before it could move to a terminal.
var ErrSignedIn = errors.New("Claude has already signed in from the browser")

func (a *AccountClient) loginArgs() []string {
	args := []string{"auth", "login", "--claudeai"}
	if a.suggested != "" {
		args = append(args, "--email="+a.suggested)
	}
	return args
}

// MoveLoginToTerminal stops the browser sign-in and runs Claude's own sign-in
// again through start, in a terminal the person types in. Its prompt takes the
// code Claude's page shows when the sign-in ends in another browser, which the
// browser callback cannot receive. Claude reads the code; Lazybox never sees
// it as anything but terminal input. WaitLogin then waits for that command.
func (a *AccountClient) MoveLoginToTerminal(ctx context.Context, start func(accounts.LoginCommand) (accounts.LoginProcess, error)) error {
	a.mu.Lock()
	if a.command == nil || a.moving || a.ctx.Err() != nil {
		a.mu.Unlock()
		return errors.New("this sign-in cannot move to a terminal")
	}
	select {
	case <-a.finished:
		a.mu.Unlock()
		return errors.New("this sign-in has already ended")
	default:
	}
	a.moving = true
	done, finished, stop := a.done, a.finished, a.stopCommand
	a.mu.Unlock()
	// From here the sign-in ends only through end: WaitLogin and Close wait.
	end := func(err error) {
		a.mu.Lock()
		a.err = err
		a.mu.Unlock()
		close(finished)
	}
	// The browser sign-in's callback must not save a login behind the one in
	// the terminal: it ends before the terminal starts.
	stop()
	select {
	case <-done:
	case <-ctx.Done():
		end(ctx.Err())
		return ctx.Err()
	}
	a.mu.Lock()
	completed := a.commandErr == nil
	a.mu.Unlock()
	if completed {
		// The browser's callback arrived first: that sign-in stands.
		end(nil)
		return ErrSignedIn
	}
	// The terminal's Claude opens the person's browser itself.
	env := make([]string, 0, len(a.env))
	for _, value := range a.env {
		key, _, _ := strings.Cut(value, "=")
		if key != "BROWSER" && key != "LAZYBOX_LOGIN_URL_FILE" {
			env = append(env, value)
		}
	}
	program, err := exec.LookPath(a.binary)
	if err == nil {
		program, err = filepath.Abs(program)
	}
	if err != nil {
		end(errors.New("Claude is not installed on the Runner's PATH"))
		return errors.New("Claude is not installed on the Runner's PATH")
	}
	process, err := start(accounts.LoginCommand{Program: program, Args: a.loginArgs(), Env: env, Dir: a.home})
	if err != nil {
		end(err)
		return err
	}
	a.mu.Lock()
	a.terminal = process
	a.mu.Unlock()
	if a.ctx.Err() != nil {
		_ = process.Stop()
	}
	go func() {
		code, err := process.Wait(a.ctx)
		if err == nil && code != 0 {
			err = errors.New("Claude's sign-in in the terminal did not complete")
		}
		if err != nil {
			_ = process.Stop()
		}
		end(err)
	}()
	return nil
}

func (a *AccountClient) WaitLogin(ctx context.Context, _ string) error {
	a.mu.Lock()
	finished := a.finished
	a.mu.Unlock()
	if finished == nil {
		return errors.New("login has not started")
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-finished:
	}
	a.mu.Lock()
	err := a.err
	a.mu.Unlock()
	if err != nil {
		return errors.New("Claude sign-in did not complete")
	}
	// Verify the persisted login from a fresh process, including its exact store.
	cmd := exec.CommandContext(ctx, a.binary, "auth", "status")
	cmd.Env = a.env
	cmd.Dir = a.home
	output, err := cmd.Output()
	if err != nil {
		return errors.New("Claude could not confirm saved authentication")
	}
	var status struct {
		LoggedIn                    bool
		AuthMethod, ConfigDirectory string
	}
	if json.Unmarshal(output, &status) != nil || !status.LoggedIn || status.AuthMethod != "claude.ai" {
		return errors.New("Claude did not confirm a saved subscription login")
	}
	actual, err := filepath.EvalSymlinks(status.ConfigDirectory)
	expected, e := filepath.EvalSymlinks(a.home)
	if err != nil || e != nil || actual != expected {
		return errors.New("Claude authentication directory did not match the private account")
	}
	return nil
}
func (a *AccountClient) Usage(context.Context) (*agent.AccountObservation, error) {
	return nil, errors.New("Claude reports usage through session events")
}
func (a *AccountClient) Close() error {
	a.closeOnce.Do(func() {
		a.cancel()
		a.mu.Lock()
		done, finished, terminal := a.done, a.finished, a.terminal
		a.mu.Unlock()
		if terminal != nil {
			_ = terminal.Stop()
		}
		if done != nil {
			<-done
		}
		if finished != nil {
			<-finished
		}
		os.RemoveAll(a.scratch)
	})
	return nil
}

// ReadUsage queries the pinned native SDK without submitting a prompt or creating
// an Engine execution. Provider credentials stay inside the isolated worker.
// node runs the worker; empty is `node` on PATH, as for Adapter.Node.
func ReadUsage(ctx context.Context, node, worker, binary string, env []string, cwd string) (*agent.AccountObservation, error) {
	if worker == "" {
		return nil, errors.New("Claude SDK worker is not configured")
	}
	if node == "" {
		node = "node"
	}
	p, err := jsonl.Start(ctx, node, []string{worker}, env, cwd)
	if err != nil {
		return nil, err
	}
	defer p.Close()
	raw, err := p.Call(ctx, "account_usage", map[string]string{"cwd": cwd, "binary": binary})
	if err != nil {
		return nil, err
	}
	var observation agent.AccountObservation
	if err = json.Unmarshal(raw, &observation); err != nil {
		return nil, err
	}
	return &observation, nil
}
