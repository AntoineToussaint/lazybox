package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/adapters/claude"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/adapters/codex"
)

type NativeAccount interface {
	// Login starts a sign-in by method (accounts.BrowserSignIn, DeviceSignIn).
	Login(context.Context, string) (accounts.Login, error)
	WaitLogin(context.Context, string) error
	Usage(context.Context) (*agent.AccountObservation, error)
	Close() error
}

// LoginCanceller is a native account that can stop a sign-in it waits on
// before its process closes (Codex releases its loopback callback port).
type LoginCanceller interface {
	CancelLogin(context.Context, string) error
}

// EmailSuggester is a native account that can fill in the address on the
// provider's sign-in page (Claude).
type EmailSuggester interface {
	SuggestEmail(string)
}

// IdentifiedAccount is a native account that says whether it is signed in now
// and to which address (empty when the provider does not say), and can sign
// out: no error means no login is left.
// TerminalLogin is a native account whose browser sign-in can move to a
// terminal the person types in (claude.MoveLoginToTerminal); WaitLogin then
// waits for the terminal's command.
type TerminalLogin interface {
	MoveLoginToTerminal(context.Context, func(accounts.LoginCommand) (accounts.LoginProcess, error)) error
}

type IdentifiedAccount interface {
	SignedInAccount(context.Context) (email string, signedIn bool, err error)
	SignOut(context.Context) error
}

// identityTimeout bounds each question to the provider after a sign-in. Each
// has its own, and a Runner shutting down still asks, so a slow answer never
// leaves another account signed in.
const identityTimeout = 10 * time.Second

func signedInAccount(ctx context.Context, client IdentifiedAccount) (string, bool, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), identityTimeout)
	defer cancel()
	return client.SignedInAccount(ctx)
}

// undoSignIn signs the subscription's folder out. When it cannot, the
// subscription is kept out of use (accounts.WrongAccount) here, and on every
// Runner that shares it (accounts.MarkUnconfirmed).
func (b *Bench) undoSignIn(ctx context.Context, id string, client IdentifiedAccount) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), identityTimeout)
	defer cancel()
	reason := accounts.NotSignedIn
	if client.SignOut(ctx) != nil {
		reason = accounts.WrongAccount
	}
	if reason == accounts.WrongAccount {
		_ = accounts.MarkUnconfirmed(b.Config.SubscriptionState, id)
	} else {
		_ = accounts.ClearUnconfirmed(b.Config.SubscriptionState, id)
	}
	_ = b.Accounts.Observe(id, agent.AccountObservation{State: "auth_required", Reason: reason})
	return reason == accounts.NotSignedIn
}

// ExpiredSignIn is said of a sign-in that ran out of time, or that this
// Runner no longer has (a restart ends one that was waiting). A request whose
// account was saved reads "added" instead (Enrollment checks saved profiles).
const ExpiredSignIn = "The sign-in took too long and was stopped. Try again when you’re ready."

// Failures a client offers a way out of (SubscriptionEnrollment.error_code).
const (
	// ErrorDeviceSignInDisabled: the account refuses device codes; the browser works.
	ErrorDeviceSignInDisabled = "device_sign_in_disabled"
	// ErrorSignInInProgress: another sign-in holds the provider's local callback.
	ErrorSignInInProgress = "sign_in_in_progress"
	// ErrorWrongAccount: signing in again used another account.
	ErrorWrongAccount = "wrong_account"
)

type Enrollment struct {
	ID        string
	State     string
	ProfileID string
	Provider  string
	Label     string
	// Method is accounts.BrowserSignIn or DeviceSignIn; empty for an imported token.
	Method    string
	URL       string
	UserCode  string
	Error     string
	ErrorCode string
	// Again signs in to the saved subscription ProfileID instead of adding one.
	Again       bool
	fingerprint [32]byte
	cancel      context.CancelFunc
	// released closes when an Again sign-in has closed the provider's process.
	released chan struct{}
	// TerminalID is the terminal the sign-in moved to (SignInInTerminal);
	// toTerminal moves it there, nil when it cannot move.
	TerminalID string
	toTerminal func(context.Context, func(accounts.LoginCommand) (accounts.LoginProcess, error)) error
}

// CanMoveToTerminal: SignInInTerminal can take this sign-in.
func (e Enrollment) CanMoveToTerminal() bool {
	return e.State == "awaiting_login" && e.toTerminal != nil && e.TerminalID == ""
}

// signInMethod resolves the requested method for provider: the browser by
// default, a device code only where the provider has one (Codex).
func signInMethod(provider, method string) (string, error) {
	switch {
	case method == "" || method == accounts.BrowserSignIn:
		return accounts.BrowserSignIn, nil
	case method == accounts.DeviceSignIn && provider == "codex":
		return accounts.DeviceSignIn, nil
	case method == accounts.DeviceSignIn:
		return "", errors.New("Claude signs in only in the browser")
	}
	return "", errors.New("sign-in method must be browser or device")
}

// loginFailure is the person's sentence and the client's code for a failed sign-in.
func loginFailure(err error, fallback string) (string, string) {
	switch {
	case errors.Is(err, codex.ErrDeviceAuthDisabled):
		return err.Error(), ErrorDeviceSignInDisabled
	case errors.Is(err, codex.ErrSignInInProgress):
		return err.Error(), ErrorSignInInProgress
	}
	return fallback, ""
}

func (b *Bench) accountClient(ctx context.Context, p accounts.Profile) (NativeAccount, error) {
	if b.AccountFactory != nil {
		return b.AccountFactory(ctx, p)
	}
	env, err := b.profileEnv(p)
	if err != nil {
		return nil, err
	}
	if p.Provider == "claude" {
		return claude.OpenAccount(ctx, b.Config.ClaudeBinary, env, p.Home)
	}
	return codex.OpenAccount(ctx, b.Config.CodexBinary, env, b.Config.State, p.Isolation == "environment")
}

// AddSubscription starts an idempotent one-time enrollment. Credentials and
// OAuth links never enter execution journals or saved client layout state.
func (b *Bench) AddSubscription(key, provider, label, token, method string) (Enrollment, error) {
	if err := b.ReloadProfiles(); err != nil {
		return Enrollment{}, err
	}
	label, labelErr := accounts.NormalizeSubscriptionLabel(label)
	if key == "" || len(key) > 128 || labelErr != nil || (provider != "claude" && provider != "codex") {
		return Enrollment{}, errors.New("request key, Claude/Codex provider and a label (max 64 bytes) required")
	}
	if provider == "claude" && token != "" {
		return Enrollment{}, accounts.ErrClaudeTokenImport
	}
	if token != "" {
		return Enrollment{}, errors.New("sign in with the provider instead; Lazybox does not import tokens")
	}
	if provider == "claude" && !b.Preferences.Snapshot().ClaudeSubscriptionSignIn {
		return Enrollment{}, ErrClaudeSignInOff
	}
	method, err := signInMethod(provider, method)
	if err != nil {
		return Enrollment{}, err
	}
	if token != "" {
		method = ""
	}
	id := subscriptionID(provider, key)
	fingerprint := sha256.Sum256([]byte(provider + "\x00" + label + "\x00" + token + "\x00" + method))
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return Enrollment{}, errors.New("Runner closed")
	}
	if old := b.enrollments[id]; old != nil {
		copy := *old
		b.mu.Unlock()
		if copy.fingerprint != fingerprint {
			return Enrollment{}, errors.New("enrollment key reused with different input")
		}
		return copy, nil
	}
	if len(b.enrollments) >= 64 {
		b.mu.Unlock()
		return Enrollment{}, errors.New("enrollment capacity reached")
	}
	for _, p := range b.Profiles() {
		if p.ID == id {
			b.mu.Unlock()
			original := p.Label
			if p.EnrollmentLabel != nil {
				original = *p.EnrollmentLabel
			}
			if p.Provider != provider || original != label {
				return Enrollment{}, errors.New("enrollment identity already exists")
			}
			return Enrollment{ID: id, State: "added", ProfileID: id, Provider: provider, Label: p.Label}, nil
		}
	}
	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Minute)
	flow := &Enrollment{ID: id, State: "starting", ProfileID: id, Provider: provider, Label: label, Method: method, fingerprint: fingerprint, cancel: cancel}
	b.enrollments[id] = flow
	b.starts.Add(1)
	copy := *flow
	b.mu.Unlock()
	go b.enrollSubscription(ctx, flow, token)
	return copy, nil
}

// SignInAgain starts an idempotent sign-in to a saved subscription whose
// sign-in is gone. The provider signs in inside the subscription's own private
// folder, so its ID, name, settings and the conversations on it stay. A
// working sign-in is refused, so it is never replaced.
func (b *Bench) SignInAgain(key, profileID, method string) (Enrollment, error) {
	if key == "" || len(key) > 128 {
		return Enrollment{}, errors.New("request key required")
	}
	// Held from the lookup on: RemoveSubscription cannot delete the folder
	// between it and the sign-in that uses it.
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.ReloadProfiles(); err != nil {
		return Enrollment{}, err
	}
	var profile accounts.Profile
	for _, p := range b.Profiles() {
		if p.ID == profileID {
			profile = p
		}
	}
	if profile.ID == "" {
		return Enrollment{}, os.ErrNotExist
	}
	if !profile.Managed || profile.Isolation != "environment" || profile.TokenFile != "" {
		return Enrollment{}, errors.New("only a subscription signed in through Lazybox can sign in again here")
	}
	if err := b.claudeSignInAllowed(profile); err != nil {
		return Enrollment{}, err
	}
	method, err := signInMethod(profile.Provider, method)
	if err != nil {
		return Enrollment{}, err
	}
	id := subscriptionID(profile.Provider, key)
	fingerprint := sha256.Sum256([]byte("again\x00" + profile.ID + "\x00" + method))
	if b.closed {
		return Enrollment{}, errors.New("Runner closed")
	}
	if old := b.enrollments[id]; old != nil {
		if old.fingerprint != fingerprint {
			return Enrollment{}, errors.New("enrollment key reused with different input")
		}
		return *old, nil
	}
	// One that is ending (cancelled to sign in another way, or failed) still
	// has its process to close: this one starts after it.
	ending := b.signInsAgain(profile.ID)
	for _, flow := range ending {
		if flow.State == "starting" || flow.State == "awaiting_login" {
			return Enrollment{}, errors.New("this subscription is already signing in; finish or cancel that first")
		}
	}
	if b.Accounts.Observation(profile.ID).State != "auth_required" {
		return Enrollment{}, errors.New("this subscription is still signed in, as far as Lazybox knows; refresh it to check")
	}
	if len(b.enrollments) >= 64 {
		return Enrollment{}, errors.New("enrollment capacity reached")
	}
	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Minute)
	flow := &Enrollment{ID: id, State: "starting", ProfileID: profile.ID, Provider: profile.Provider, Label: profile.Label, Method: method, Again: true, fingerprint: fingerprint, cancel: cancel, released: make(chan struct{})}
	b.enrollments[id] = flow
	b.starts.Add(1)
	go b.signInAgain(ctx, flow, profile, ending)
	return *flow, nil
}

// signInsAgain are the sign-ins still using the saved profile's private
// folder, their provider's process included; b.mu is held.
func (b *Bench) signInsAgain(profileID string) []*Enrollment {
	var using []*Enrollment
	for _, flow := range b.enrollments {
		if !flow.Again || flow.ProfileID != profileID {
			continue
		}
		select {
		case <-flow.released:
		default:
			using = append(using, flow)
		}
	}
	return using
}

// signInAgain never creates, registers or removes a profile: whatever happens,
// the saved subscription and its folder stay.
func (b *Bench) signInAgain(ctx context.Context, flow *Enrollment, p accounts.Profile, ending []*Enrollment) {
	defer b.starts.Done()
	defer flow.cancel()
	finish := func(state, message, code string) {
		b.mu.Lock()
		flow.State, flow.Error, flow.ErrorCode = state, message, code
		flow.URL, flow.UserCode, flow.toTerminal = "", "", nil
		b.mu.Unlock()
	}
	// Runs after the provider's process is closed (deferred below).
	defer close(flow.released)
	for _, previous := range ending {
		// Always closes: its process is stopped once it has ended.
		<-previous.released
	}
	if ctx.Err() != nil {
		finish("cancelled", "", "")
		return
	}
	// The one that was ending had signed in after all.
	if len(ending) > 0 && b.Accounts.Observation(p.ID).State != "auth_required" {
		finish("added", "", "")
		return
	}
	release, err := accounts.LockSignIn(b.Config.SubscriptionState, p.ID)
	if errors.Is(err, accounts.ErrSigningIn) {
		finish("failed", "Another Lazybox is signing in to this subscription. Finish or cancel that first, then try again.", "")
		return
	}
	if err != nil {
		finish("failed", "Could not open this subscription's private storage.", "")
		return
	}
	defer release()
	// Another Runner sharing the subscriptions may have removed it: its
	// folder is gone, and a login written now would be in a folder nothing
	// lists. This Runner's list only learns of additions.
	saved, err := accounts.LoadProfiles(b.Config.SubscriptionState)
	if err != nil {
		finish("failed", "Could not read your saved subscriptions.", "")
		return
	}
	if !slices.ContainsFunc(saved, func(s accounts.Profile) bool { return s.ID == p.ID }) {
		finish("failed", "This subscription was removed. Add it again in Settings → Subscriptions.", "")
		return
	}
	// What this Runner last saw may be old: another one sharing the
	// subscription can have signed in since. A login that works is kept.
	_, err = b.RefreshSubscription(ctx, p.ID)
	if errors.Is(err, errRefreshBusy) {
		// Not the provider's answer: this Runner did not ask.
		finish("failed", "Lazybox is busy checking your subscriptions. Try again in a moment.", "")
		return
	}
	if err == nil && b.Accounts.Observation(p.ID).State != "auth_required" {
		finish("added", "", "")
		return
	}
	// Once started, the provider's process outlives a Cancel or a shutdown
	// until Close, so it can stop its own sign-in, or say whose sign-in it has
	// just saved.
	life, stopClient := context.WithCancel(context.WithoutCancel(ctx))
	defer stopClient()
	cancelStart := context.AfterFunc(ctx, stopClient)
	client, err := b.accountClient(life, p)
	started := cancelStart()
	if err == nil {
		defer client.Close()
	}
	if !started {
		finish("cancelled", "", "")
		return
	}
	if err != nil {
		finish("failed", "Could not start the native account client.", "")
		return
	}
	expected := b.Accounts.Observation(p.ID).Email
	if suggester, ok := client.(EmailSuggester); ok && expected != "" {
		suggester.SuggestEmail(expected)
	}
	login, err := client.Login(ctx, flow.Method)
	if err == nil {
		b.mu.Lock()
		if flow.State == "starting" {
			flow.State, flow.URL, flow.UserCode = "awaiting_login", login.URL, login.Code
			flow.toTerminal = terminalLogin(client, flow.Method)
		}
		b.mu.Unlock()
		err = client.WaitLogin(ctx, login.ID)
	}
	identified, identifies := client.(IdentifiedAccount)
	if err != nil {
		if canceller, ok := client.(LoginCanceller); ok && login.ID != "" {
			stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			_ = canceller.CancelLogin(stop, login.ID)
			cancel()
		}
		// The provider may have saved a login before this ended: another
		// account's is undone here too. Nothing signs in after CancelLogin.
		if identifies && expected != "" && login.ID != "" {
			if email, signedIn, e := signedInAccount(ctx, identified); e != nil || (signedIn && !strings.EqualFold(email, expected)) {
				b.undoSignIn(ctx, p.ID, identified)
			}
		}
		if ctx.Err() == nil {
			message, code := loginFailure(err, "Provider sign-in did not complete.")
			finish("failed", message, code)
			return
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			finish("expired", ExpiredSignIn, "")
		} else {
			finish("cancelled", "", "")
		}
		return
	}
	// The provider has saved the new sign-in: a late Cancel no longer applies.
	if identifies && expected != "" {
		email, signedIn, err := signedInAccount(ctx, identified)
		if err != nil || !signedIn || !strings.EqualFold(email, expected) {
			message, code := "Your browser signed in as "+email+", but this subscription is "+expected+".", ErrorWrongAccount
			if err != nil || !signedIn || email == "" {
				message, code = "Lazybox could not confirm that this sign-in is "+expected+".", ""
			}
			if b.undoSignIn(ctx, p.ID, identified) {
				message += " That sign-in was not kept. Switch accounts in your browser, or finish in a terminal, and try again."
			} else {
				message += " Lazybox could not undo that sign-in. Do not use this subscription until you have signed in to it as " + expected + "."
			}
			finish("failed", message, code)
			return
		}
	}
	// Confirmed as its own: every Runner may use it again.
	if err = accounts.ClearUnconfirmed(b.Config.SubscriptionState, p.ID); err != nil {
		finish("failed", "Signed in, but Lazybox could not record it. Refresh this subscription.", "")
		return
	}
	// Agents may use it at once; the provider's own report follows.
	if err = b.Accounts.Observe(p.ID, agent.AccountObservation{State: "available", Email: expected}); err != nil {
		finish("failed", "Signed in, but Lazybox could not record it. Refresh this subscription.", "")
		return
	}
	finish("added", "", "")
	if p.Provider == "claude" {
		_, _ = b.RefreshSubscription(b.ctx, p.ID)
		return
	}
	quotaCtx, stopQuota := context.WithTimeout(b.ctx, 20*time.Second)
	defer stopQuota()
	if observation, err := client.Usage(quotaCtx); err == nil {
		_ = b.Accounts.Observe(p.ID, *observation)
	}
}
func (b *Bench) enrollSubscription(ctx context.Context, flow *Enrollment, token string) {
	defer b.starts.Done()
	defer flow.cancel()
	finish := func(state, message string) {
		b.mu.Lock()
		flow.State = state
		flow.Error = message
		flow.URL = ""
		flow.UserCode = ""
		flow.toTerminal = nil
		b.mu.Unlock()
	}
	if flow.Provider == "claude" && token != "" {
		if ctx.Err() != nil {
			finish("cancelled", "")
			return
		}
		_, err := accounts.Enroll(ctx, b.Config.SubscriptionState, flow.ProfileID, "claude", "", strings.NewReader(token), nil, io.Discard, io.Discard, flow.Label)
		token = ""
		if err != nil {
			finish("failed", "Could not save this subscription. Existing profiles were not changed.")
			return
		}
		if err = b.ReloadProfiles(); err != nil {
			finish("failed", "Subscription saved, but the account registry could not reload.")
			return
		}
		finish("added", "")
		return
	}
	p, err := accounts.PrepareLogin(b.Config.SubscriptionState, flow.ProfileID, flow.Provider, flow.Label)
	if err != nil {
		finish("failed", "Could not create private account storage.")
		return
	}
	dir := filepath.Dir(p.Home)
	committed := false
	exitUnconfirmed := false
	defer func() {
		if !committed && !exitUnconfirmed {
			_ = os.RemoveAll(dir)
		}
	}()
	client, err := b.accountClient(ctx, p)
	if err != nil {
		finish("failed", "Could not start the native account client.")
		return
	}
	defer func() {
		if client.Close() != nil {
			exitUnconfirmed = true
		}
	}()
	fail := func(err error, fallback string) {
		message, code := loginFailure(err, fallback)
		finish("failed", message)
		b.mu.Lock()
		flow.ErrorCode = code
		b.mu.Unlock()
	}
	login, err := client.Login(ctx, flow.Method)
	if err != nil {
		fail(err, "The provider could not start sign-in. Your existing accounts were not changed.")
		return
	}
	b.mu.Lock()
	flow.State = "awaiting_login"
	flow.URL = login.URL
	flow.UserCode = login.Code
	flow.toTerminal = terminalLogin(client, flow.Method)
	b.mu.Unlock()
	if err = client.WaitLogin(ctx, login.ID); err != nil {
		if ctx.Err() != nil {
			// Stop the provider's sign-in itself (Codex frees its callback
			// port) before its process is closed.
			if canceller, ok := client.(LoginCanceller); ok {
				stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				_ = canceller.CancelLogin(stop, login.ID)
				cancel()
			}
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				finish("expired", ExpiredSignIn)
			} else {
				finish("cancelled", "")
			}
		} else {
			fail(err, "Provider sign-in did not complete.")
		}
		return
	}
	// Commit and cancellation are serialized; a completed login is never deleted
	// because a late Cancel request arrived while metadata was being persisted.
	b.mu.Lock()
	if ctx.Err() != nil {
		b.mu.Unlock()
		finish("cancelled", "")
		return
	}
	err = accounts.StoreProfile(b.Config.SubscriptionState, p)
	if err != nil {
		if saved, readErr := accounts.LoadProfiles(b.Config.SubscriptionState); readErr == nil {
			for _, registered := range saved {
				if registered.ID == p.ID {
					committed = true
				}
			}
		}
	}
	if err == nil {
		committed = true
		err = b.ReloadProfiles()
	}
	if err != nil {
		b.mu.Unlock()
		finish("failed", "Sign-in completed but account registration failed.")
		return
	}
	flow.State = "added"
	flow.URL = ""
	flow.UserCode = ""
	flow.toTerminal = nil
	b.mu.Unlock()
	// Reading quota is optional and never consumes a model turn.
	if p.Provider == "claude" {
		_, _ = b.RefreshSubscription(ctx, p.ID)
		return
	}
	quotaCtx, stopQuota := context.WithTimeout(ctx, 20*time.Second)
	defer stopQuota()
	if observation, err := client.Usage(quotaCtx); err == nil {
		_ = b.Accounts.Observe(p.ID, *observation)
	}
}
func (b *Bench) Enrollment(id string) (Enrollment, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	flow := b.enrollments[id]
	if flow == nil {
		for _, p := range b.Profiles() {
			if p.ID == id {
				return Enrollment{ID: id, State: "added", ProfileID: id, Provider: p.Provider, Label: p.Label}, nil
			}
		}
		return Enrollment{}, os.ErrNotExist
	}
	return *flow, nil
}
func (b *Bench) CancelEnrollment(id string) (Enrollment, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	flow := b.enrollments[id]
	if flow == nil {
		return Enrollment{}, os.ErrNotExist
	}
	if flow.State == "starting" || flow.State == "awaiting_login" {
		flow.cancel()
		flow.State = "cancelling"
		flow.URL = ""
		flow.UserCode = ""
		flow.toTerminal = nil
	}
	return *flow, nil
}

// RenameSubscription changes the name of an enrolled account by its stable ID.
func (b *Bench) RenameSubscription(id, label string) (accounts.Profile, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	profile, err := accounts.RenameProfile(b.Config.SubscriptionState, id, label)
	if err != nil {
		return accounts.Profile{}, err
	}
	if err := b.ReloadProfiles(); err != nil {
		return accounts.Profile{}, err
	}
	if flow := b.enrollments[id]; flow != nil && flow.State == "added" {
		flow.Label = profile.Label
	}
	return profile, nil
}

// errRefreshBusy: this Runner did not ask the provider (it is closing, or
// already asking about four subscriptions).
var errRefreshBusy = errors.New("Runner closed or quota refresh capacity reached")

// RefreshSubscription reads native quota without creating an agent conversation.
// Both adapters use native account/usage queries; no model prompt is submitted.
func (b *Bench) RefreshSubscription(ctx context.Context, id string) (accounts.Profile, error) {
	if err := b.ReloadProfiles(); err != nil {
		return accounts.Profile{}, err
	}
	var profile accounts.Profile
	for _, p := range b.Profiles() {
		if p.ID == id {
			profile = p
		}
	}
	if profile.ID == "" {
		return profile, os.ErrNotExist
	}
	if !profile.Managed || profile.Isolation != "environment" {
		return profile, errors.New("local CLI sign-ins are read-only references; add a private subscription to refresh quota")
	}
	b.mu.Lock()
	if b.closed || b.probes >= 4 {
		b.mu.Unlock()
		return profile, errRefreshBusy
	}
	b.probes++
	b.starts.Add(1)
	b.mu.Unlock()
	defer func() { b.mu.Lock(); b.probes--; b.mu.Unlock(); b.starts.Done() }()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	stop := context.AfterFunc(b.ctx, cancel)
	defer stop()
	var observation *agent.AccountObservation
	var err error
	if profile.Provider == "claude" && b.AccountFactory == nil {
		var env []string
		env, err = b.profileEnv(profile)
		if err == nil {
			observation, err = claude.ReadUsage(ctx, b.Config.Node, b.Config.Worker, claudeProgram(b.Config), env, profile.Home)
		}
	} else {
		var client NativeAccount
		client, err = b.accountClient(ctx, profile)
		if err == nil {
			defer client.Close()
			observation, err = client.Usage(ctx)
		}
	}
	if err != nil {
		return profile, errors.New("Provider quota unavailable; retained observations were kept")
	}
	if observation.State == "unknown" && len(observation.Windows) == 0 {
		return profile, errors.New("Provider did not report subscription quota; retained observations were kept")
	}
	known := b.Accounts.Observation(id).Email
	if err = b.Accounts.Observe(id, *observation); err != nil {
		return profile, err
	}
	// The provider's own word on the folder: no login, or the subscription's
	// own address. Either lifts a mark another Runner may have set.
	if accounts.LoginGone(*observation) || (known != "" && strings.EqualFold(observation.Email, known)) {
		if err = accounts.ClearUnconfirmed(b.Config.SubscriptionState, id); err != nil {
			return profile, err
		}
	}
	return profile, nil
}

// ClearSubscriptionLimit forgets an account's recorded limit at its owner's
// word, without asking the provider: any saved subscription, CLI sign-ins
// included. The next provider report replaces it either way.
func (b *Bench) ClearSubscriptionLimit(id string) (accounts.Profile, error) {
	for _, p := range b.Profiles() {
		if p.ID == id {
			return p, b.Accounts.Clear(id)
		}
	}
	return accounts.Profile{}, os.ErrNotExist
}

// PendingEnrollments exposes resumable view references, never one-time codes or URLs.
func (b *Bench) PendingEnrollments() []Enrollment {
	b.mu.Lock()
	defer b.mu.Unlock()
	values := []Enrollment{}
	for _, flow := range b.enrollments {
		if flow.State == "starting" || flow.State == "awaiting_login" || flow.State == "cancelling" {
			value := *flow
			value.URL = ""
			value.UserCode = ""
			values = append(values, value)
		}
	}
	sort.Slice(values, func(i, j int) bool { return values[i].ID < values[j].ID })
	return values
}

func subscriptionID(provider, key string) string {
	digest := sha256.Sum256([]byte(provider + "\x00" + key))
	return provider + "-" + hex.EncodeToString(digest[:8])
}

// EnrollmentForRequest recovers a lost acknowledgement without retaining a token
// or reproducing the server's enrollment identity algorithm in a client.
func (b *Bench) EnrollmentForRequest(provider, key string) (Enrollment, error) {
	if key == "" || len(key) > 128 || (provider != "codex" && provider != "claude") {
		return Enrollment{}, errors.New("valid provider and enrollment request key required")
	}
	return b.Enrollment(subscriptionID(provider, key))
}
