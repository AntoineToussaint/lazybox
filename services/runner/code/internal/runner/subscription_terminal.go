package runner

import (
	"context"
	"errors"
	"os"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/terminals"
)

// terminalLogin is how a browser sign-in moves to a terminal, or nil.
func terminalLogin(client NativeAccount, method string) func(context.Context, func(accounts.LoginCommand) (accounts.LoginProcess, error)) error {
	mover, ok := client.(TerminalLogin)
	if !ok || method != accounts.BrowserSignIn {
		return nil
	}
	return mover.MoveLoginToTerminal
}

// terminalProcess is a sign-in command running in a Lazybox terminal.
type terminalProcess struct{ t *terminals.Terminal }

func (p terminalProcess) Wait(ctx context.Context) (int, error) {
	status, err := p.t.Wait(ctx)
	if err != nil {
		return 0, err
	}
	if status.ExitCode == nil {
		return 0, errors.New("the sign-in terminal closed before Claude finished")
	}
	return *status.ExitCode, nil
}
func (p terminalProcess) Stop() error { return p.t.Close() }

// SignInInTerminal moves a browser sign-in waiting for the person to the
// provider's own sign-in in a terminal of the workspace collectionID. A
// sign-in that ends in another browser than the one it started in (an email
// link opened elsewhere) never reaches the provider's local callback; the
// provider's prompt in the terminal takes the code its page shows instead. The
// person types or pastes it into the provider's program: Lazybox carries
// terminal input and never reads it as a credential. The enrollment then
// confirms the account as it does after the browser.
func (b *Bench) SignInInTerminal(enrollmentID, collectionID string, cols, rows uint16, requestKey string) (*terminals.Terminal, error) {
	if b.Collections == nil || b.Terminals == nil {
		return nil, errors.New("workspaces unavailable")
	}
	c, err := b.Collections.Get(collectionID)
	if err != nil {
		return nil, err
	}
	if c.State == "deleting" || c.State == "deleted" {
		return nil, errors.New("workspace is being deleted")
	}
	b.mu.Lock()
	flow := b.enrollments[enrollmentID]
	if flow == nil {
		b.mu.Unlock()
		return nil, os.ErrNotExist
	}
	if flow.TerminalID != "" {
		id := flow.TerminalID
		b.mu.Unlock()
		return b.Terminals.Get(id)
	}
	if !flow.CanMoveToTerminal() {
		b.mu.Unlock()
		return nil, errors.New("this sign-in is not waiting for you, or cannot continue in a terminal")
	}
	move, label := flow.toTerminal, flow.Label
	// Taken now: a second request cannot start another terminal.
	flow.toTerminal = nil
	ctx := context.Background()
	b.mu.Unlock()
	var started *terminals.Terminal
	err = move(ctx, func(command accounts.LoginCommand) (accounts.LoginProcess, error) {
		t, err := b.Terminals.Start(terminals.Spec{CollectionID: collectionID, Place: terminals.SubscriptionSignInPlace, Cwd: command.Dir, Title: "Sign in · " + label, Shell: command.Program, Args: command.Args, Env: command.Env, Cols: cols, Rows: rows}, requestKey)
		if err != nil {
			return nil, err
		}
		started = t
		return terminalProcess{t}, nil
	})
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	if flow.State == "awaiting_login" {
		// The browser link no longer signs in: its callback has stopped.
		flow.TerminalID, flow.URL = started.Status().ID, ""
	}
	b.mu.Unlock()
	return started, nil
}
