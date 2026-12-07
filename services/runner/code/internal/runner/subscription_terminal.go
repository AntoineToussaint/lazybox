package runner

import (
	"context"
	"errors"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/terminals"
)

// A provider's own sign-in (Claude's `auth login`) runs in a terminal of the
// Runner from its start, not in a workspace's: the person can add a
// subscription with no workspace open, and find the sign-in again from any
// window. The browser opens its page as before. When the sign-in ends in
// another browser than the one it started in (an email link opened
// elsewhere), the provider's callback never comes; the person then opens
// that terminal (Finish in a terminal) and pastes, at the provider's own
// prompt, the code its page shows for this same attempt. The provider reads
// the code; Lazybox carries it as terminal input only, never as a credential.

// terminalProcess is a sign-in command running in one of the Runner's terminals.
type terminalProcess struct {
	b *Bench
	t *terminals.Terminal
}

func (p terminalProcess) Wait(ctx context.Context) (int, error) {
	status, err := p.t.Wait(ctx)
	if err != nil {
		return 0, err
	}
	if status.ExitCode == nil {
		return 0, errors.New("the sign-in terminal closed before the provider finished")
	}
	return *status.ExitCode, nil
}

// Stop hangs the terminal up and forgets it: a sign-in's terminal goes with it.
func (p terminalProcess) Stop() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return p.b.hangUpTerminal(ctx, p.t.Status().ID)
}

func (p terminalProcess) Terminal() string { return p.t.Status().ID }

// signInTerminal starts a subscription's sign-in command in a terminal of the
// Runner (terminals.RunnerOwner), titled with the subscription's name. Each
// sign-in starts its own: no request key, so no other terminal can stand in
// for it.
func (b *Bench) signInTerminal(label string) func(accounts.LoginCommand) (accounts.LoginProcess, error) {
	return func(command accounts.LoginCommand) (accounts.LoginProcess, error) {
		t, err := b.Terminals.Start(terminals.Spec{CollectionID: terminals.RunnerOwner, Place: terminals.SubscriptionSignInPlace, Cwd: command.Dir, Title: "Sign in · " + label, Shell: command.Program, Args: command.Args, Env: command.Env, Cols: 80, Rows: 16}, "")
		if err != nil {
			return nil, err
		}
		return terminalProcess{b: b, t: t}, nil
	}
}
