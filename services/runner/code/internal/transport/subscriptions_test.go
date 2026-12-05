package transport

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/adapters/codex"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type fakeNativeAccount struct {
	authorize  chan struct{}
	closed     atomic.Bool
	loginError error
	// startError fails Login itself (Codex could not start its sign-in).
	startError error
	method     atomic.Value
	cancelled  atomic.Value
	// usage replaces the fixture's quota report when set.
	usage atomic.Pointer[agent.AccountObservation]
	// gone: there is no working login until WaitLogin succeeds.
	gone atomic.Bool
}

// goneAccount is a provider whose login is gone.
func goneAccount(authorize chan struct{}) *fakeNativeAccount {
	f := &fakeNativeAccount{authorize: authorize}
	f.gone.Store(true)
	return f
}

func TestAccountWireIncludesProviderEmail(t *testing.T) {
	wire := wireAccount(&agent.AccountObservation{State: "available", Email: "provider@example.invalid"})
	if wire.Email != "provider@example.invalid" {
		t.Fatal("provider identity omitted")
	}
	if wireAccount(&agent.AccountObservation{State: "unknown"}).Email != "" {
		t.Fatal("invented missing identity")
	}
}

func (f *fakeNativeAccount) Login(_ context.Context, method string) (codex.Login, error) {
	f.method.Store(method)
	if f.startError != nil {
		return codex.Login{}, f.startError
	}
	if method == accounts.DeviceSignIn {
		return codex.Login{ID: "native-login", URL: "https://auth.openai.com/codex/device", Code: "FIXTURE-CODE"}, nil
	}
	return codex.Login{ID: "native-login", URL: "https://auth.openai.com/oauth/authorize?state=fixture"}, nil
}
func (f *fakeNativeAccount) CancelLogin(_ context.Context, id string) error {
	f.cancelled.Store(id)
	return nil
}
func (f *fakeNativeAccount) WaitLogin(ctx context.Context, _ string) error {
	select {
	case <-f.authorize:
		if f.loginError == nil {
			f.gone.Store(false)
		}
		return f.loginError
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (f *fakeNativeAccount) Usage(context.Context) (*agent.AccountObservation, error) {
	if f.gone.Load() {
		return &agent.AccountObservation{State: "auth_required", Reason: "not_signed_in"}, nil
	}
	if usage := f.usage.Load(); usage != nil {
		value := *usage
		return &value, nil
	}
	return &agent.AccountObservation{State: "available", Plan: "plus", Windows: []agent.UsageWindow{{Name: "codex:primary", UsedPercent: 45, DurationMinutes: 300, ResetAt: time.Now().Add(time.Hour).Unix()}, {Name: "codex:secondary", UsedPercent: 60, DurationMinutes: 10080}}}, nil
}
func (f *fakeNativeAccount) Close() error { f.closed.Store(true); return nil }
func enrollmentState(t *testing.T, s *Service, id, want string) *pb.SubscriptionEnrollment {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		value, err := s.GetSubscriptionEnrollment(context.Background(), &pb.SubscriptionEnrollmentRequest{EnrollmentId: id})
		if err != nil {
			t.Fatal(err)
		}
		if value.State == want {
			return value
		}
		if time.Now().After(deadline) {
			t.Fatalf("wanted %s: %+v", want, value)
		}
		time.Sleep(time.Millisecond * 5)
	}
}
func TestSettingsCodexSignInRegistersLiveAndRetainsUsageWithoutStartingAgent(t *testing.T) {
	s, a := collectionService(t)
	native := &fakeNativeAccount{authorize: make(chan struct{})}
	s.Bench.AccountFactory = func(ctx context.Context, p accounts.Profile) (runner.NativeAccount, error) {
		if p.Isolation != "environment" || !strings.HasPrefix(p.Home, s.Bench.Config.State+string(os.PathSeparator)) {
			t.Error("login escaped isolated context")
		}
		return native, nil
	}
	request := func() *pb.AddSubscriptionRequest {
		return &pb.AddSubscriptionRequest{RequestKey: "stable-request", Provider: "codex", Label: "Work", SignInMethod: "device"}
	}
	first, err := s.AddSubscription(context.Background(), request())
	if err != nil {
		t.Fatal(err)
	}
	retry, err := s.AddSubscription(context.Background(), request())
	if err != nil || retry.Id != first.Id {
		t.Fatal("duplicate enrollment", err)
	}
	waiting := enrollmentState(t, s, first.Id, "awaiting_login")
	if waiting.UserCode != "FIXTURE-CODE" || waiting.SignInUrl == "" {
		t.Fatal("native auth context missing")
	}
	info, err := s.Info(context.Background(), &pb.InfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(info.PendingEnrollments) != 1 || info.PendingEnrollments[0].SignInUrl != "" || info.PendingEnrollments[0].UserCode != "" {
		t.Fatal("one-time auth data leaked into ordinary Info")
	}
	close(native.authorize)
	enrollmentState(t, s, first.Id, "added")
	deadline := time.Now().Add(5 * time.Second)
	for {
		info, _ = s.Info(context.Background(), &pb.InfoRequest{})
		var added *pb.Profile
		for _, p := range info.Profiles {
			if p.Id == first.ProfileId {
				added = p
			}
		}
		if added != nil && added.Availability != nil && len(added.Availability.Windows) == 2 {
			if added.Label != "Work" || added.Availability.Windows[0].UsedPercent != 45 || added.Availability.ObservedAtUnixMillis == 0 {
				t.Fatalf("bad usage: %+v", added)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("new account/usage not visible without restart")
		}
		time.Sleep(time.Millisecond * 5)
	}
	if a.Session != nil || len(s.Bench.List()) != 0 {
		t.Fatal("account sign-in started inference")
	}
	metadata, err := os.ReadFile(filepath.Join(s.Bench.Config.State, "accounts", "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(metadata), "FIXTURE-CODE") || strings.Contains(string(metadata), "auth.openai.com") {
		t.Fatal("one-time auth state persisted in account metadata")
	}
	if _, err = s.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "stable-request", Provider: "codex", Label: "changed", SignInMethod: "device"}); err == nil {
		t.Fatal("request identity reused")
	}
	refreshed, err := s.RefreshSubscription(context.Background(), &pb.RefreshSubscriptionRequest{ProfileId: first.ProfileId})
	if err != nil || len(refreshed.Availability.Windows) != 2 {
		t.Fatal(refreshed, err)
	}
	renamed, err := s.RenameSubscription(context.Background(), &pb.RenameSubscriptionRequest{ProfileId: first.ProfileId, Label: "  Team  "})
	if err != nil || renamed.Id != first.ProfileId || renamed.Label != "Team" || len(renamed.Availability.Windows) != 2 {
		t.Fatal("rename lost account identity or usage", renamed, err)
	}
	saved, err := accounts.LoadProfiles(s.Bench.Config.SubscriptionState)
	if err != nil || len(saved) != 1 || saved[0].ID != first.ProfileId || saved[0].Label != "Team" || saved[0].EnrollmentLabel == nil || *saved[0].EnrollmentLabel != "Work" {
		t.Fatal("rename was not persisted with the original enrollment label", saved, err)
	}
	retry, err = s.AddSubscription(context.Background(), request())
	if err != nil || retry.Id != first.Id || retry.Label != "Team" {
		t.Fatal("enrollment retry lost the renamed account", retry, err)
	}
	info, err = s.Info(context.Background(), &pb.InfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range info.Profiles {
		if p.Id == first.ProfileId && p.Label != "Team" {
			t.Fatal("Info returned the old name")
		}
	}
	if _, err := s.RenameSubscription(context.Background(), &pb.RenameSubscriptionRequest{ProfileId: first.ProfileId, Label: " "}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("blank name: %v", err)
	}
	if _, err := s.RenameSubscription(context.Background(), &pb.RenameSubscriptionRequest{ProfileId: "codex-default", Label: "Team"}); status.Code(err) != codes.NotFound {
		t.Fatalf("unmanaged account: %v", err)
	}

}

func TestRenameSubscriptionIsOwnerOnly(t *testing.T) {
	method := pb.RunnerService_RenameSubscription_FullMethodName
	_, agentAllowed := agentRPCs[method]
	_, terminalAllowed := terminalRPCs[method]
	_, deviceAllowed := deviceRPCs[method]
	if agentAllowed || terminalAllowed || deviceAllowed {
		t.Fatalf("%s allows a scoped credential", method)
	}
	f := newAuthorityFixture(t)
	ctx := timeout(t)
	_, _, token := f.open(t)
	request := &pb.RenameSubscriptionRequest{ProfileId: "codex-default", Label: "Work"}
	if _, err := f.client.RenameSubscription(bearer(ctx, token), request); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("agent credential got %v, want PermissionDenied", err)
	}
	if _, err := f.client.RenameSubscription(ctx, request); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("no credential got %v, want Unauthenticated", err)
	}
}

// Mark available: the owner clears a recorded limit, on any subscription
// (a CLI sign-in too); an account with no limit, or an unknown one, says so.
func TestClearSubscriptionLimitIsTheOwnersWordAndOwnerOnly(t *testing.T) {
	method := pb.RunnerService_ClearSubscriptionLimit_FullMethodName
	_, agentAllowed := agentRPCs[method]
	_, terminalAllowed := terminalRPCs[method]
	_, deviceAllowed := deviceRPCs[method]
	if agentAllowed || terminalAllowed || deviceAllowed {
		t.Fatalf("%s allows a scoped credential", method)
	}
	service, _ := collectionService(t)
	ctx := context.Background()
	reset := time.Now().Add(time.Hour).Unix()
	if err := service.Bench.Accounts.Observe("claude-default", agent.AccountObservation{State: "exhausted", ResetAt: reset}); err != nil {
		t.Fatal(err)
	}
	profile, err := service.ClearSubscriptionLimit(ctx, &pb.ClearSubscriptionLimitRequest{ProfileId: "claude-default"})
	if err != nil {
		t.Fatal(err)
	}
	if profile.Availability.GetState() != "available" || profile.Availability.GetResetAt() != 0 || !service.Bench.Accounts.Eligible("claude-default", time.Now(), "") {
		t.Fatalf("limit kept: %+v", profile.Availability)
	}
	if _, err = service.ClearSubscriptionLimit(ctx, &pb.ClearSubscriptionLimitRequest{ProfileId: "claude-default"}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("clearing again got %v, want FailedPrecondition", err)
	}
	if _, err = service.ClearSubscriptionLimit(ctx, &pb.ClearSubscriptionLimitRequest{ProfileId: "missing"}); status.Code(err) != codes.NotFound {
		t.Fatalf("unknown subscription got %v, want NotFound", err)
	}
	f := newAuthorityFixture(t)
	_, _, token := f.open(t)
	if _, err = f.client.ClearSubscriptionLimit(bearer(timeout(t), token), &pb.ClearSubscriptionLimitRequest{ProfileId: "claude-default"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("agent credential got %v, want PermissionDenied", err)
	}
}

// Lazybox does not store Claude.ai credentials (CLAUDE_COMPLIANCE.md): a
// subscription token sent from Settings is refused, wiped from the request,
// and nothing is registered.
func TestSettingsRefusesAClaudeSubscriptionToken(t *testing.T) {
	s, a := collectionService(t)
	request := &pb.AddSubscriptionRequest{RequestKey: "claude-personal", Provider: "claude", Label: "Personal", SubscriptionToken: "fixture-private-subscription"}
	if _, err := s.AddSubscription(context.Background(), request); err == nil || !strings.Contains(err.Error(), "does not store Claude subscription tokens") {
		t.Fatalf("token imported: %v", err)
	}
	if request.SubscriptionToken != "" {
		t.Fatal("secret retained on RPC request object")
	}
	if profiles, err := accounts.LoadProfiles(s.Bench.Config.State); err != nil || len(profiles) != 0 || a.Session != nil {
		t.Fatal(profiles, err)
	}
}
func TestSettingsCancellationDoesNotRegisterOrChangeCurrentAccounts(t *testing.T) {
	s, _ := collectionService(t)
	native := &fakeNativeAccount{authorize: make(chan struct{})}
	s.Bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) { return native, nil }
	flow, err := s.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "cancel-request", Provider: "codex", Label: "Cancelled"})
	if err != nil {
		t.Fatal(err)
	}
	enrollmentState(t, s, flow.Id, "awaiting_login")
	if _, err = s.CancelSubscriptionEnrollment(context.Background(), &pb.SubscriptionEnrollmentRequest{EnrollmentId: flow.Id}); err != nil {
		t.Fatal(err)
	}
	enrollmentState(t, s, flow.Id, "cancelled")
	if len(s.Bench.Profiles()) != 2 {
		t.Fatal("cancelled subscription registered")
	}
	// Codex's own sign-in is stopped too (account/login/cancel), freeing its callback port.
	if native.cancelled.Load() != "native-login" {
		t.Fatal("the provider's sign-in was not cancelled")
	}
	deadline := time.Now().Add(time.Second)
	for !native.closed.Load() {
		if time.Now().After(deadline) {
			t.Fatal("native login not closed")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestEnrollmentReceiptRecoversAfterRunnerRestartWithoutTokenReplay(t *testing.T) {
	state := t.TempDir()
	bench, err := runner.New(runner.Config{State: state})
	if err != nil {
		t.Fatal(err)
	}
	authorized := make(chan struct{})
	close(authorized)
	bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) {
		return &fakeNativeAccount{authorize: authorized}, nil
	}
	service := &Service{Bench: bench}
	flow, err := service.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "lost-ack", Provider: "codex", Label: "Work"})
	if err != nil {
		t.Fatal(err)
	}
	enrollmentState(t, service, flow.Id, "added")
	if _, err := service.RenameSubscription(context.Background(), &pb.RenameSubscriptionRequest{ProfileId: flow.ProfileId, Label: "Renamed Work"}); err != nil {
		t.Fatal(err)
	}

	if err = bench.Close(); err != nil {
		t.Fatal(err)
	}
	restored, err := runner.New(runner.Config{State: state})
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	service.Bench = restored
	receipt, err := service.GetSubscriptionEnrollment(context.Background(), &pb.SubscriptionEnrollmentRequest{RequestKey: "lost-ack", Provider: "codex"})
	if err != nil || receipt.Id != flow.Id || receipt.State != "added" || receipt.SignInUrl != "" || receipt.UserCode != "" {
		t.Fatal(receipt, err)
	}
	retry, err := service.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "lost-ack", Provider: "codex", Label: "Work"})
	if err != nil || retry.Id != flow.Id || retry.Label != "Renamed Work" {
		t.Fatal("renaming must preserve the original enrollment request across restart", retry, err)
	}

	missing, err := service.GetSubscriptionEnrollment(context.Background(), &pb.SubscriptionEnrollmentRequest{RequestKey: "never-accepted", Provider: "codex"})
	if err != nil || missing.State != "expired" || missing.Error != runner.ExpiredSignIn || strings.Contains(missing.Error, "tracked") {
		t.Fatal(missing, err)
	}
}

func TestSharedSubscriptionsAcrossRunnersAndRestart(t *testing.T) {
	shared, workState, devState := t.TempDir(), t.TempDir(), t.TempDir()
	work, err := runner.New(runner.Config{State: workState, SubscriptionState: shared})
	if err != nil {
		t.Fatal(err)
	}
	defer work.Close()
	dev, err := runner.New(runner.Config{State: devState, SubscriptionState: shared})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { dev.Close() }()
	ws, ds := &Service{Bench: work}, &Service{Bench: dev}
	signedIn := make(chan struct{})
	close(signedIn)
	work.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) {
		return &fakeNativeAccount{authorize: signedIn}, nil
	}
	flow, err := ws.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "shared-first", Provider: "codex", Label: "Saved account"})
	if err != nil {
		t.Fatal(err)
	}
	enrollmentState(t, ws, flow.Id, "added")
	info, err := ds.Info(context.Background(), &pb.InfoRequest{})
	if err != nil || !info.SharedSubscriptions || len(info.Profiles) != 3 || !info.Profiles[2].Managed {
		t.Fatal("other Runner did not discover enrollment", info, err)
	}
	if _, err := ws.RenameSubscription(context.Background(), &pb.RenameSubscriptionRequest{ProfileId: flow.ProfileId, Label: "Shared Work"}); err != nil {
		t.Fatal(err)
	}
	info, err = ds.Info(context.Background(), &pb.InfoRequest{})
	if err != nil || len(info.Profiles) != 3 || info.Profiles[2].Id != flow.ProfileId || info.Profiles[2].Label != "Shared Work" {
		t.Fatal("other Runner kept the old label", info, err)
	}

	data, _ := json.Marshal(info)
	if strings.Contains(string(data), "fixture-shared-token") || strings.Contains(string(data), shared) {
		t.Fatal("private credential or storage path leaked")
	}
	// Enrollment in the other direction uses the same private provider home.
	authorized := make(chan struct{})
	close(authorized)
	dev.AccountFactory = func(_ context.Context, p accounts.Profile) (runner.NativeAccount, error) {
		if !strings.HasPrefix(p.Home, filepath.Join(shared, "accounts")+string(os.PathSeparator)) {
			t.Error("login used Runner-local storage", p.Home)
		}
		return &fakeNativeAccount{authorize: authorized}, nil
	}
	codex, err := ds.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "shared-codex", Provider: "codex", Label: "Shared Codex"})
	if err != nil {
		t.Fatal(err)
	}
	enrollmentState(t, ds, codex.Id, "added")
	info, err = ws.Info(context.Background(), &pb.InfoRequest{})
	if err != nil || len(info.Profiles) != 4 {
		t.Fatal("Working did not discover Dev enrollment", info, err)
	}
	saved, err := accounts.LoadProfiles(shared)
	if err != nil || len(saved) != 2 {
		t.Fatal(saved, err)
	}
	for _, state := range []string{workState, devState} {
		local, err := accounts.LoadProfiles(state)
		if err != nil || len(local) != 0 {
			t.Fatal("credentials copied into channel", local, err)
		}
	}
	if err = dev.Close(); err != nil {
		t.Fatal(err)
	}
	dev, err = runner.New(runner.Config{State: devState, SubscriptionState: shared})
	if err != nil {
		t.Fatal(err)
	}
	ds.Bench = dev
	info, err = ds.Info(context.Background(), &pb.InfoRequest{})
	if err != nil || len(info.Profiles) != 4 {
		t.Fatal("shared subscriptions lost on restart", info, err)
	}
	after, _ := accounts.LoadProfiles(shared)
	for i := range saved {
		if saved[i].Home != after[i].Home || saved[i].TokenFile != after[i].TokenFile {
			t.Fatal("restart relocated native credential store")
		}
	}
	if _, err = runner.New(runner.Config{State: t.TempDir(), SubscriptionState: "relative"}); err == nil {
		t.Fatal("accepted relative shared store")
	}
}

// A refresh that finds the provider login gone (the Claude worker's
// not_signed_in) succeeds: the card reads sign-in required, not a failed
// refresh over a stale "available", and the last usage windows stay.
func TestRefreshRecordsALoginThatIsGoneAndKeepsUsage(t *testing.T) {
	s, _ := collectionService(t)
	native := &fakeNativeAccount{authorize: make(chan struct{})}
	close(native.authorize)
	s.Bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) { return native, nil }
	flow, err := s.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "gone", Provider: "codex", Label: "Work", SignInMethod: "device"})
	if err != nil {
		t.Fatal(err)
	}
	enrollmentState(t, s, flow.Id, "added")
	first, err := s.RefreshSubscription(context.Background(), &pb.RefreshSubscriptionRequest{ProfileId: flow.ProfileId})
	if err != nil || first.Availability.State != "available" || len(first.Availability.Windows) != 2 {
		t.Fatal(first, err)
	}
	native.usage.Store(&agent.AccountObservation{State: "auth_required", Reason: "not_signed_in"})
	gone, err := s.RefreshSubscription(context.Background(), &pb.RefreshSubscriptionRequest{ProfileId: flow.ProfileId})
	if err != nil {
		t.Fatal("a login that is gone was reported as a failed refresh:", err)
	}
	if gone.Availability.State != "auth_required" || gone.Availability.Reason != "not_signed_in" || len(gone.Availability.Windows) != 2 {
		t.Fatalf("sign-in required not recorded with the last usage: %+v", gone.Availability)
	}
}

func TestSettingsCannotRefreshOrManageLocalCliAuthentication(t *testing.T) {
	service, _ := collectionService(t)
	calls := 0
	service.Bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) { calls++; return nil, nil }
	for _, id := range []string{"claude-default", "codex-default"} {
		if _, err := service.RefreshSubscription(context.Background(), &pb.RefreshSubscriptionRequest{ProfileId: id}); err == nil {
			t.Fatal("Settings accessed local CLI authentication")
		}
	}
	if calls != 0 {
		t.Fatal("native account process started against local CLI auth")
	}
	info, err := service.Info(context.Background(), &pb.InfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range info.Profiles {
		if profile.Managed {
			t.Fatal("local CLI profile presented as a managed subscription")
		}
	}
}

func TestClaudeBrowserEnrollmentRegistersOnlyAfterNativeConfirmation(t *testing.T) {
	s, _ := collectionService(t)
	allowClaudeSignIn(t, s)
	native := &fakeNativeAccount{authorize: make(chan struct{})}
	s.Bench.AccountFactory = func(ctx context.Context, p accounts.Profile) (runner.NativeAccount, error) {
		if p.Provider != "claude" || !p.NativeLogin || !p.Managed || p.Home != filepath.Join(s.Bench.Config.State, "accounts", p.ID, "claude") {
			t.Error("Claude login lacks a private native credential context")
		}
		return native, nil
	}
	flow, err := s.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "browser-claude", Provider: "claude", Label: "Personal"})
	if err != nil {
		t.Fatal(err)
	}
	enrollmentState(t, s, flow.Id, "awaiting_login")
	if len(s.Bench.Profiles()) != 2 {
		t.Fatal("unconfirmed account registered")
	}
	close(native.authorize)
	enrollmentState(t, s, flow.Id, "added")
	saved, err := accounts.LoadProfiles(s.Bench.Config.State)
	if err != nil || len(saved) != 1 || !saved[0].NativeLogin || saved[0].TokenFile != "" {
		t.Fatal("native account was not retained", err)
	}
	if len(s.Bench.List()) != 0 {
		t.Fatal("enrollment started an agent")
	}
}

func TestCodexDisabledDeviceSignInExplainsPrerequisite(t *testing.T) {
	s, _ := collectionService(t)
	native := &fakeNativeAccount{authorize: make(chan struct{}), loginError: codex.ErrDeviceAuthDisabled}
	close(native.authorize)
	s.Bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) { return native, nil }
	flow, err := s.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "device-disabled", Provider: "codex", Label: "Work", SignInMethod: "device"})
	if err != nil {
		t.Fatal(err)
	}
	failed := enrollmentState(t, s, flow.Id, "failed")
	if failed.Error != codex.ErrDeviceAuthDisabled.Error() || failed.ErrorCode != runner.ErrorDeviceSignInDisabled || failed.SignInMethod != "device" || failed.UserCode != "" || failed.SignInUrl != "" {
		t.Fatalf("wrong failed enrollment: %+v", failed)
	}
	for _, p := range s.Bench.Profiles() {
		if p.ID == flow.ProfileId {
			t.Fatal("failed login registered account")
		}
	}
	// The way out the client offers: the same account, in the browser.
	browser := &fakeNativeAccount{authorize: make(chan struct{})}
	s.Bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) { return browser, nil }
	retry, err := s.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "device-disabled-browser", Provider: "codex", Label: "Work", SignInMethod: "browser"})
	if err != nil {
		t.Fatal(err)
	}
	waiting := enrollmentState(t, s, retry.Id, "awaiting_login")
	if waiting.SignInMethod != "browser" || waiting.UserCode != "" || !strings.HasPrefix(waiting.SignInUrl, "https://auth.openai.com/oauth/") || browser.method.Load() != "browser" {
		t.Fatalf("browser retry: %+v", waiting)
	}
	close(browser.authorize)
	enrollmentState(t, s, retry.Id, "added")
}

// Codex signs in through the browser unless a code is asked for: no device
// code is involved, and the page calls back to Codex on the Runner's computer.
func TestCodexSignsInWithTheBrowserByDefault(t *testing.T) {
	s, _ := collectionService(t)
	native := &fakeNativeAccount{authorize: make(chan struct{})}
	s.Bench.AccountFactory = func(_ context.Context, p accounts.Profile) (runner.NativeAccount, error) {
		if p.Isolation != "environment" || p.Home != filepath.Join(s.Bench.Config.State, "accounts", p.ID, "codex") {
			t.Error("browser sign-in escaped the profile's own CODEX_HOME", p.Home)
		}
		return native, nil
	}
	flow, err := s.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "browser-codex", Provider: "codex", Label: "Work"})
	if err != nil {
		t.Fatal(err)
	}
	if flow.SignInMethod != "browser" {
		t.Fatalf("default method: %+v", flow)
	}
	waiting := enrollmentState(t, s, flow.Id, "awaiting_login")
	if waiting.SignInUrl == "" || waiting.UserCode != "" || native.method.Load() != "browser" {
		t.Fatalf("browser sign-in: %+v", waiting)
	}
	// The same request asked again with the method spelled out is the same request.
	if again, err := s.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "browser-codex", Provider: "codex", Label: "Work", SignInMethod: "browser"}); err != nil || again.Id != flow.Id {
		t.Fatal("explicit default is a different request", err)
	}
	// ... but asking for a code under the same request key is not.
	if _, err := s.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "browser-codex", Provider: "codex", Label: "Work", SignInMethod: "device"}); err == nil {
		t.Fatal("request key reused for another sign-in method")
	}
	close(native.authorize)
	enrollmentState(t, s, flow.Id, "added")
	for _, bad := range []*pb.AddSubscriptionRequest{
		{RequestKey: "claude-code", Provider: "claude", Label: "Personal", SignInMethod: "device"},
		{RequestKey: "codex-other", Provider: "codex", Label: "Other", SignInMethod: "carrier-pigeon"},
	} {
		if _, err := s.AddSubscription(context.Background(), bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

func TestCodexBrowserSignInSaysWhenAnotherSignInHoldsTheCallback(t *testing.T) {
	s, _ := collectionService(t)
	native := &fakeNativeAccount{startError: codex.ErrSignInInProgress}
	s.Bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) { return native, nil }
	flow, err := s.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "port-busy", Provider: "codex", Label: "Work"})
	if err != nil {
		t.Fatal(err)
	}
	failed := enrollmentState(t, s, flow.Id, "failed")
	if failed.ErrorCode != runner.ErrorSignInInProgress || failed.Error != codex.ErrSignInInProgress.Error() || failed.SignInUrl != "" {
		t.Fatalf("port busy: %+v", failed)
	}
	if !strings.Contains(failed.Error, "Another Codex sign-in is in progress") {
		t.Fatal(failed.Error)
	}
	// Any other failure to start stays private and offers nothing specific.
	other := &fakeNativeAccount{startError: errors.New("adapter account/login/start: secret detail")}
	s.Bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) { return other, nil }
	flow, err = s.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "other-failure", Provider: "codex", Label: "Work"})
	if err != nil {
		t.Fatal(err)
	}
	failed = enrollmentState(t, s, flow.Id, "failed")
	if failed.ErrorCode != "" || strings.Contains(failed.Error, "secret") {
		t.Fatalf("private failure: %+v", failed)
	}
}

// allowClaudeSignIn turns Claude sign-in in Lazybox on, as the person does in
// Settings → Agents & workspaces → Claude (off by default; CLAUDE_COMPLIANCE.md).
func allowClaudeSignIn(t *testing.T, s *Service) {
	t.Helper()
	settings, err := s.GetRunnerSettings(context.Background(), &pb.InfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	settings.ClaudeSubscriptionSignIn = true
	if _, err = s.SaveRunnerSettings(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
}

// identifiedAccount is a native account that names who signed in.
type identifiedAccount struct {
	*fakeNativeAccount
	email     string
	suggested atomic.Value
	signedOut atomic.Bool
	// slowName: the provider does not answer who signed in.
	slowName bool
	// keepsLogin: signing out fails.
	keepsLogin bool
}

func (a *identifiedAccount) SuggestEmail(email string) { a.suggested.Store(email) }
func (a *identifiedAccount) SignedInAccount(ctx context.Context) (string, bool, error) {
	if a.slowName {
		<-ctx.Done()
	}
	if ctx.Err() != nil {
		return "", false, ctx.Err()
	}
	return a.email, true, nil
}
func (a *identifiedAccount) SignOut(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if a.keepsLogin {
		return errors.New("still signed in")
	}
	a.signedOut.Store(true)
	return nil
}

// signedOutSubscription saves a Codex subscription whose sign-in is then lost,
// with a file in its private folder that must survive every attempt.
func signedOutSubscription(t *testing.T, s *Service) (accounts.Profile, string) {
	t.Helper()
	native := &fakeNativeAccount{authorize: make(chan struct{})}
	close(native.authorize)
	s.Bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) { return native, nil }
	flow, err := s.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "first", Provider: "codex", Label: "Work"})
	if err != nil {
		t.Fatal(err)
	}
	enrollmentState(t, s, flow.Id, "added")
	// The quota read that follows "added" must not land after the sign-out below.
	for deadline := time.Now().Add(5 * time.Second); !native.closed.Load(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("first sign-in not closed")
		}
	}
	saved, err := accounts.LoadProfiles(s.Bench.Config.SubscriptionState)
	if err != nil || len(saved) != 1 {
		t.Fatal(saved, err)
	}
	kept := filepath.Join(saved[0].Home, "kept")
	if err = os.WriteFile(kept, []byte("history"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.Bench.Accounts.Observe(saved[0].ID, agent.AccountObservation{State: "auth_required", Email: "work@example.invalid"}); err != nil {
		t.Fatal(err)
	}
	return saved[0], kept
}

func TestSignInAgainKeepsTheSubscriptionAndItsFolder(t *testing.T) {
	s, _ := collectionService(t)
	profile, kept := signedOutSubscription(t, s)
	ctx := context.Background()
	unchanged := func(step string) {
		t.Helper()
		saved, err := accounts.LoadProfiles(s.Bench.Config.SubscriptionState)
		if err != nil || len(saved) != 1 || saved[0].ID != profile.ID || saved[0].Home != profile.Home || saved[0].Label != "Work" {
			t.Fatalf("%s changed the saved subscription: %+v %v", step, saved, err)
		}
		if _, err = os.Stat(kept); err != nil {
			t.Fatalf("%s touched the private folder: %v", step, err)
		}
	}
	again := func(key string, native runner.NativeAccount) *pb.SubscriptionEnrollment {
		t.Helper()
		s.Bench.AccountFactory = func(_ context.Context, p accounts.Profile) (runner.NativeAccount, error) {
			if p.ID != profile.ID || p.Home != profile.Home {
				t.Errorf("signed in outside the subscription's own folder: %+v", p)
			}
			return native, nil
		}
		// Never refused because the one before it is still closing.
		flow, err := s.AddSubscription(ctx, &pb.AddSubscriptionRequest{RequestKey: key, ProfileId: profile.ID})
		if err != nil {
			t.Fatal(err)
		}
		if flow.ProfileId != profile.ID || flow.Id == profile.ID || !flow.SignInAgain || flow.Label != "Work" {
			t.Fatalf("not a sign-in to the saved subscription: %+v", flow)
		}
		return flow
	}

	// Cancelled: still signed out, nothing removed; one sign-in at a time.
	waiting := goneAccount(make(chan struct{}))
	flow := again("cancel", waiting)
	enrollmentState(t, s, flow.Id, "awaiting_login")
	if _, err := s.AddSubscription(ctx, &pb.AddSubscriptionRequest{RequestKey: "second", ProfileId: profile.ID}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("a second sign-in at once got %v", err)
	}
	if _, err := s.RemoveSubscription(ctx, &pb.RemoveSubscriptionRequest{ProfileId: profile.ID}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("removed while signing in: %v", err)
	}
	if _, err := s.CancelSubscriptionEnrollment(ctx, &pb.SubscriptionEnrollmentRequest{EnrollmentId: flow.Id}); err != nil {
		t.Fatal(err)
	}
	// Straight away, as "Use a code instead" does: it waits for the cancelled
	// one's process to close, then starts.
	next := goneAccount(make(chan struct{}))
	switched := again("switch", next)
	enrollmentState(t, s, switched.Id, "awaiting_login")
	if !waiting.closed.Load() || waiting.cancelled.Load() != "native-login" {
		t.Fatal("the next sign-in started before the cancelled one was closed")
	}
	enrollmentState(t, s, flow.Id, "cancelled")
	unchanged("cancelling")
	next.loginError = errors.New("refused")
	close(next.authorize)
	enrollmentState(t, s, switched.Id, "failed")

	// Failed.
	refused := goneAccount(make(chan struct{}))
	refused.loginError = errors.New("secret detail")
	close(refused.authorize)
	if failed := enrollmentState(t, s, again("fail", refused).Id, "failed"); strings.Contains(failed.Error, "secret") {
		t.Fatal(failed.Error)
	}
	unchanged("failing")

	// Another account: signed out again, and the subscription stays signed out.
	done := make(chan struct{})
	close(done)
	other := &identifiedAccount{fakeNativeAccount: goneAccount(done), email: "other@example.invalid"}
	wrong := enrollmentState(t, s, again("wrong", other).Id, "failed")
	if wrong.ErrorCode != runner.ErrorWrongAccount || !strings.Contains(wrong.Error, "other@example.invalid") || !strings.Contains(wrong.Error, "work@example.invalid") || !other.signedOut.Load() {
		t.Fatalf("wrong account kept: %+v", wrong)
	}
	if got := s.Bench.Accounts.Observation(profile.ID); got.State != "auth_required" || got.Email != "work@example.invalid" {
		t.Fatalf("wrong account recorded: %+v", got)
	}
	unchanged("the wrong account")

	// The right one, whatever the address's case.
	right := &identifiedAccount{fakeNativeAccount: goneAccount(done), email: "Work@example.invalid"}
	added := enrollmentState(t, s, again("right", right).Id, "added")
	if right.signedOut.Load() || right.suggested.Load() != "work@example.invalid" || added.SignInUrl != "" {
		t.Fatalf("right account: %+v", added)
	}
	if got := s.Bench.Accounts.Observation(profile.ID); got.State != "available" {
		t.Fatalf("still signed out: %+v", got)
	}
	unchanged("signing in")

	// A working sign-in is never replaced, and a CLI sign-in is not Lazybox's.
	for deadline := time.Now().Add(5 * time.Second); !right.closed.Load(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("sign-in not closed")
		}
	}
	for _, id := range []string{profile.ID, "codex-default"} {
		if _, err := s.AddSubscription(ctx, &pb.AddSubscriptionRequest{RequestKey: "refused-" + id, ProfileId: id}); status.Code(err) != codes.FailedPrecondition {
			t.Fatalf("%s got %v, want FailedPrecondition", id, err)
		}
	}
	if _, err := s.AddSubscription(ctx, &pb.AddSubscriptionRequest{RequestKey: "missing", ProfileId: "missing"}); status.Code(err) != codes.NotFound {
		t.Fatalf("unknown subscription got %v, want NotFound", err)
	}
}

// Signing in again is a Claude sign-in Lazybox offers: the same gate as adding one.
func TestSignInAgainNeedsClaudeSignInOn(t *testing.T) {
	s, _ := collectionService(t)
	profile, err := accounts.PrepareLogin(s.Bench.Config.SubscriptionState, "claude-saved", "claude", "Home")
	if err != nil {
		t.Fatal(err)
	}
	if err = accounts.StoreProfile(s.Bench.Config.SubscriptionState, profile); err != nil {
		t.Fatal(err)
	}
	if err = s.Bench.Accounts.Observe(profile.ID, agent.AccountObservation{State: "auth_required"}); err != nil {
		t.Fatal(err)
	}
	s.Bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) {
		t.Error("a Claude sign-in started while it is off")
		return nil, errors.New("off")
	}
	if _, err = s.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "off", ProfileId: profile.ID}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("got %v, want FailedPrecondition", err)
	}
	allowClaudeSignIn(t, s)
	native := goneAccount(make(chan struct{}))
	s.Bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) { return native, nil }
	flow, err := s.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "on", ProfileId: profile.ID})
	if err != nil {
		t.Fatal(err)
	}
	enrollmentState(t, s, flow.Id, "awaiting_login")
}

// A card keeps its account: no report, from a refresh or an agent, can put
// another account on it, or make that one the address later sign-ins expect.
func TestRefreshNeverMovesASubscriptionToAnotherAccount(t *testing.T) {
	s, _ := collectionService(t)
	profile, _ := signedOutSubscription(t, s)
	native := &fakeNativeAccount{authorize: make(chan struct{})}
	s.Bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) { return native, nil }
	native.usage.Store(&agent.AccountObservation{State: "available", Email: "other@example.invalid", Plan: "max"})
	if _, err := s.RefreshSubscription(context.Background(), &pb.RefreshSubscriptionRequest{ProfileId: profile.ID}); err != nil {
		t.Fatal(err)
	}
	// An agent still running on the wrong account reports capacity, unnamed.
	if err := s.Bench.Accounts.Observe(profile.ID, agent.AccountObservation{State: "available"}); err != nil {
		t.Fatal(err)
	}
	if got := s.Bench.Accounts.Observation(profile.ID); got.Email != "work@example.invalid" || got.State != "auth_required" || got.Reason != "wrong_account" || got.Plan == "max" {
		t.Fatalf("the subscription moved to another account: %+v", got)
	}
	// The right account clears it.
	native.usage.Store(&agent.AccountObservation{State: "available", Email: "WORK@example.invalid"})
	if _, err := s.RefreshSubscription(context.Background(), &pb.RefreshSubscriptionRequest{ProfileId: profile.ID}); err != nil {
		t.Fatal(err)
	}
	if got := s.Bench.Accounts.Observation(profile.ID); got.State != "available" {
		t.Fatalf("the right account is still refused: %+v", got)
	}
}

// The provider can save a login that Lazybox then sees as cancelled or
// unconfirmed, or cannot name: another account is never left in the folder.
func TestSignInAgainUndoesAnotherAccountHoweverItEnds(t *testing.T) {
	for _, end := range []string{"cancelled", "unconfirmed", "unnamed", "unanswered", "shutdown"} {
		t.Run(end, func(t *testing.T) {
			s, _ := collectionService(t)
			profile, _ := signedOutSubscription(t, s)
			other := &identifiedAccount{fakeNativeAccount: goneAccount(make(chan struct{})), email: "other@example.invalid"}
			s.Bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) { return other, nil }
			switch end {
			case "unconfirmed":
				other.loginError = errors.New("could not confirm")
			case "unnamed":
				other.email = ""
			case "unanswered":
				other.slowName = true
			}
			flow, err := s.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: end, ProfileId: profile.ID})
			if err != nil {
				t.Fatal(err)
			}
			enrollmentState(t, s, flow.Id, "awaiting_login")
			if end == "shutdown" {
				if err = s.Bench.Close(); err != nil {
					t.Fatal(err)
				}
			} else if end == "cancelled" {
				if _, err = s.CancelSubscriptionEnrollment(context.Background(), &pb.SubscriptionEnrollmentRequest{EnrollmentId: flow.Id}); err != nil {
					t.Fatal(err)
				}
				enrollmentState(t, s, flow.Id, "cancelled")
			} else {
				close(other.authorize)
				for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
					if now, err := s.Bench.Enrollment(flow.Id); err != nil || now.State == "failed" {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("the sign-in did not fail")
					}
				}
			}
			if !other.signedOut.Load() {
				t.Fatal("another account was left signed in")
			}
			if got := s.Bench.Accounts.Observation(profile.ID); got.State != "auth_required" || got.Email != "work@example.invalid" {
				t.Fatalf("recorded: %+v", got)
			}
		})
	}
}

// Dev and Working share logins but not what they last saw: a sign-in started
// from a stale "signed out" finds the working login and keeps it.
func TestSignInAgainKeepsALoginThatWorks(t *testing.T) {
	s, _ := collectionService(t)
	profile, _ := signedOutSubscription(t, s)
	working := &fakeNativeAccount{authorize: make(chan struct{})}
	working.usage.Store(&agent.AccountObservation{State: "available", Email: "work@example.invalid"})
	s.Bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) { return working, nil }
	flow, err := s.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "stale", ProfileId: profile.ID})
	if err != nil {
		t.Fatal(err)
	}
	enrollmentState(t, s, flow.Id, "added")
	if working.method.Load() != nil {
		t.Fatal("a sign-in started over a working login")
	}
}

// Another Runner sharing the subscriptions (Dev and Working) neither signs in
// to, nor removes, one that is being signed in to here.
func TestOneRunnerSignsInToASharedSubscriptionAtATime(t *testing.T) {
	shared := t.TempDir()
	open := func() *Service {
		bench, err := runner.New(runner.Config{State: t.TempDir(), SubscriptionState: shared})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = bench.Close() })
		return &Service{Bench: bench}
	}
	work, dev := open(), open()
	profile, err := accounts.PrepareLogin(shared, "codex-shared", "codex", "Shared")
	if err == nil {
		err = accounts.StoreProfile(shared, profile)
	}
	if err != nil {
		t.Fatal(err)
	}
	start := func(s *Service, key string) (*pb.SubscriptionEnrollment, *fakeNativeAccount) {
		t.Helper()
		native := goneAccount(make(chan struct{}))
		s.Bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) { return native, nil }
		if err := s.Bench.Accounts.Observe(profile.ID, agent.AccountObservation{State: "auth_required"}); err != nil {
			t.Fatal(err)
		}
		flow, err := s.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: key, ProfileId: profile.ID})
		if err != nil {
			t.Fatal(err)
		}
		return flow, native
	}
	first, _ := start(work, "work")
	enrollmentState(t, work, first.Id, "awaiting_login")
	second, native := start(dev, "dev")
	if failed := enrollmentState(t, dev, second.Id, "failed"); failed.ErrorCode != "" || !strings.Contains(failed.Error, "Another Lazybox") || native.method.Load() != nil {
		t.Fatalf("both signed in to one folder: %+v", failed)
	}
	if _, err = dev.RemoveSubscription(context.Background(), &pb.RemoveSubscriptionRequest{ProfileId: profile.ID}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("removed while another Runner signs in: %v", err)
	}
	if _, err = os.Stat(profile.Home); err != nil {
		t.Fatal(err)
	}
	if _, err = work.CancelSubscriptionEnrollment(context.Background(), &pb.SubscriptionEnrollmentRequest{EnrollmentId: first.Id}); err != nil {
		t.Fatal(err)
	}
	enrollmentState(t, work, first.Id, "cancelled")
	// Free again once its process is closed.
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, err = dev.RemoveSubscription(context.Background(), &pb.RemoveSubscriptionRequest{ProfileId: profile.ID}); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
	}
}

// A login Lazybox could not undo keeps the subscription out of use until the
// provider names the right account or reports no login at all.
func TestALoginThatCouldNotBeUndoneStaysBlocked(t *testing.T) {
	for _, email := range []string{"other@example.invalid", ""} {
		t.Run("named "+email, func(t *testing.T) {
			s, _ := collectionService(t)
			profile, _ := signedOutSubscription(t, s)
			other := &identifiedAccount{fakeNativeAccount: goneAccount(make(chan struct{})), email: email, keepsLogin: true}
			close(other.authorize)
			s.Bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) { return other, nil }
			flow, err := s.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "kept", ProfileId: profile.ID})
			if err != nil {
				t.Fatal(err)
			}
			if failed := enrollmentState(t, s, flow.Id, "failed"); !strings.Contains(failed.Error, "could not undo") {
				t.Fatal(failed.Error)
			}
			// An agent's own failure, then capacity, name nobody.
			for _, report := range []agent.AccountObservation{{State: "auth_required", Reason: "authentication_failed"}, {State: "exhausted"}, {State: "available"}} {
				if err = s.Bench.Accounts.Observe(profile.ID, report); err != nil {
					t.Fatal(err)
				}
			}
			if got := s.Bench.Accounts.Observation(profile.ID); got.State != "auth_required" || got.Reason != accounts.WrongAccount || got.Email != "work@example.invalid" {
				t.Fatalf("unblocked: %+v", got)
			}
			for _, report := range []agent.AccountObservation{{State: "auth_required", Reason: "not_signed_in"}, {State: "available"}} {
				if err = s.Bench.Accounts.Observe(profile.ID, report); err != nil {
					t.Fatal(err)
				}
			}
			if got := s.Bench.Accounts.Observation(profile.ID); got.State != "available" {
				t.Fatalf("blocked with no login left: %+v", got)
			}
		})
	}
}

// Flagged as another account's, a subscription starts no agent.
func TestNoAgentStartsOnAnotherAccountsLogin(t *testing.T) {
	s, _ := collectionService(t)
	profile, _ := signedOutSubscription(t, s)
	if err := s.Bench.Accounts.Observe(profile.ID, agent.AccountObservation{State: "available", Email: "other@example.invalid"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenSession(context.Background(), &pb.OpenSessionRequest{ProfileId: profile.ID, Cwd: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "another account") {
		t.Fatalf("an agent started on another account: %v", err)
	}
}

// sharedRunners opens Working and Dev on one account store, and saves a Codex
// subscription in it that both last saw signed out as work@example.invalid.
func sharedRunners(t *testing.T) (work, dev *Service, profile accounts.Profile) {
	t.Helper()
	shared := t.TempDir()
	open := func() *Service {
		bench, err := runner.New(runner.Config{State: t.TempDir(), SubscriptionState: shared})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = bench.Close() })
		return &Service{Bench: bench}
	}
	work, dev = open(), open()
	profile, err := accounts.PrepareLogin(shared, "codex-shared", "codex", "Shared")
	if err == nil {
		err = accounts.StoreProfile(shared, profile)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []*Service{work, dev} {
		if err = s.Bench.ReloadProfiles(); err != nil {
			t.Fatal(err)
		}
		for _, report := range []agent.AccountObservation{{State: "available", Email: "work@example.invalid"}, {State: "auth_required", Reason: "authentication_failed"}} {
			if err = s.Bench.Accounts.Observe(profile.ID, report); err != nil {
				t.Fatal(err)
			}
		}
	}
	return work, dev, profile
}

// A login Working could not undo starts no agent on Dev either, which shares
// the folder but not Working's record of it.
func TestALoginThatCouldNotBeUndoneBlocksEveryRunner(t *testing.T) {
	work, dev, profile := sharedRunners(t)
	other := &identifiedAccount{fakeNativeAccount: goneAccount(make(chan struct{})), email: "other@example.invalid", keepsLogin: true}
	close(other.authorize)
	work.Bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) { return other, nil }
	flow, err := work.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "kept", ProfileId: profile.ID})
	if err != nil {
		t.Fatal(err)
	}
	if failed := enrollmentState(t, work, flow.Id, "failed"); !strings.Contains(failed.Error, "could not undo") {
		t.Fatal(failed.Error)
	}
	// Dev's last word on it is an agent's, which names nobody.
	if err = dev.Bench.Accounts.Observe(profile.ID, agent.AccountObservation{State: "available"}); err != nil {
		t.Fatal(err)
	}
	if _, err = dev.OpenSession(context.Background(), &pb.OpenSessionRequest{ProfileId: profile.ID, Cwd: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "another account") {
		t.Fatalf("Dev started an agent on another account's login: %v", err)
	}
	// The provider names the subscription's own address: usable again.
	right := &fakeNativeAccount{authorize: make(chan struct{})}
	right.usage.Store(&agent.AccountObservation{State: "available", Email: "work@example.invalid"})
	dev.Bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) { return right, nil }
	if _, err = dev.Bench.RefreshSubscription(context.Background(), profile.ID); err != nil {
		t.Fatal(err)
	}
	if accounts.Unconfirmed(dev.Bench.Config.SubscriptionState, profile.ID) {
		t.Fatal("still blocked once the provider named the right account")
	}
}

// A subscription Dev removed is not signed in to, nor brought back, by
// Working, whose list still has it.
func TestSignInAgainRefusesASubscriptionAnotherRunnerRemoved(t *testing.T) {
	work, dev, profile := sharedRunners(t)
	if _, err := dev.RemoveSubscription(context.Background(), &pb.RemoveSubscriptionRequest{ProfileId: profile.ID}); err != nil {
		t.Fatal(err)
	}
	native := goneAccount(make(chan struct{}))
	close(native.authorize)
	work.Bench.AccountFactory = func(context.Context, accounts.Profile) (runner.NativeAccount, error) { return native, nil }
	flow, err := work.AddSubscription(context.Background(), &pb.AddSubscriptionRequest{RequestKey: "late", ProfileId: profile.ID})
	if err != nil {
		t.Fatal(err)
	}
	if failed := enrollmentState(t, work, flow.Id, "failed"); !strings.Contains(failed.Error, "removed") || native.method.Load() != nil {
		t.Fatalf("signed in to a removed subscription: %+v", failed)
	}
	if _, err = os.Stat(profile.Home); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed folder came back: %v", err)
	}
}

// A Claude sign-in runs, from its start, in a terminal of the Runner: no
// workspace is needed, and any window finds it by the enrollment's
// terminal_id. When the sign-in ends in another browser, the code that
// attempt's page shows, typed at Claude's prompt there, signs in; one from
// another attempt does not.
func TestClaudeSignInRunsInARunnerTerminalAndTakesThatAttemptsCode(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("Python native CLI fixture unavailable")
	}
	binary := filepath.Join(t.TempDir(), "claude")
	fixture := `#!/usr/bin/env python3
import os,sys,json,subprocess,secrets
home=os.environ['CLAUDE_CONFIG_DIR']
if sys.argv[1:4]==['auth','login','--claudeai']:
 state=secrets.token_hex(8)
 subprocess.run([os.environ['BROWSER'],'https://claude.com/cai/oauth/authorize?state='+state+'&redirect_uri=http%3A%2F%2Flocalhost%3A54321%2Fcallback'],check=True)
 print("If the browser didn't open, visit:\nhttps://claude.ai/oauth/authorize?state="+state,flush=True)
 code=input('Paste code here if prompted > ').strip()
 if code!='code-for-'+state:
  print("That code wasn't accepted.");sys.exit(1)
 open(home+'/fixture-auth','w').write('x')
elif sys.argv[1:]==['auth','status']:
 if not os.path.isfile(home+'/fixture-auth'):
  print(json.dumps({'loggedIn':False}));sys.exit(1)
 print(json.dumps({'loggedIn':True,'authMethod':'claude.ai','configDirectory':home,'email':'me@example.invalid'}))
else:sys.exit(1)
`
	if err := os.WriteFile(binary, []byte(fixture), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"this attempt's code", "another attempt's code"} {
		t.Run(mode, func(t *testing.T) {
			// A fresh Runner: no workspace exists, none is selected.
			s, _ := collectionService(t)
			allowClaudeSignIn(t, s)
			s.Bench.Config.ClaudeBinary = binary
			ctx := context.Background()
			flow, err := s.AddSubscription(ctx, &pb.AddSubscriptionRequest{RequestKey: "claude-" + strings.ReplaceAll(mode, " ", "-"), Provider: "claude", Label: "Personal"})
			if err != nil {
				t.Fatal(err)
			}
			waiting := enrollmentState(t, s, flow.Id, "awaiting_login")
			if waiting.TerminalId == "" || waiting.SignInUrl == "" {
				t.Fatalf("the sign-in does not say where it runs: %+v", waiting)
			}
			// The Runner's, found by its id from any window; no workspace lists it.
			all, err := s.ListTerminals(ctx, &pb.ListTerminalsRequest{})
			if err != nil {
				t.Fatal(err)
			}
			var shown *pb.TerminalStatus
			for _, terminal := range all.Terminals {
				if terminal.Id == waiting.TerminalId {
					shown = terminal
				}
			}
			if shown == nil || shown.Place != "subscription-sign-in" {
				t.Fatalf("the sign-in terminal is not listed: %+v", all.Terminals)
			}
			collection := createTestCollection(t, s)
			if mine, _ := s.ListTerminals(ctx, &pb.ListTerminalsRequest{CollectionId: collection.Id}); len(mine.Terminals) != 0 {
				t.Fatalf("a workspace lists the Runner's sign-in: %+v", mine.Terminals)
			}
			// What the person reads on the page this attempt's link opens.
			terminal, err := s.Bench.Terminals.Get(waiting.TerminalId)
			if err != nil {
				t.Fatal(err)
			}
			var output []byte
			var state string
			for after := uint64(0); state == ""; {
				read, cancel := context.WithTimeout(ctx, 5*time.Second)
				data, offset, _, err := terminal.Next(read, after)
				cancel()
				if err != nil {
					t.Fatalf("the terminal never showed the attempt's link: %v %q", err, output)
				}
				output, after = append(output, data...), offset+uint64(len(data))
				if _, rest, ok := strings.Cut(string(output), "authorize?state="); ok && strings.Contains(rest, "Paste code") {
					state = strings.TrimSpace(strings.SplitN(rest, "\n", 2)[0])
				}
			}
			code := "code-for-" + state
			if mode == "another attempt's code" {
				code = "code-for-an-earlier-attempt"
			}
			if _, err = s.WriteTerminal(ctx, &pb.WriteTerminalRequest{TerminalId: waiting.TerminalId, Data: []byte(code + "\r")}); err != nil {
				t.Fatal(err)
			}
			if mode == "another attempt's code" {
				enrollmentState(t, s, flow.Id, "failed")
				return
			}
			done := enrollmentState(t, s, flow.Id, "added")
			if done.TerminalId != "" {
				t.Fatalf("a finished sign-in still names its terminal: %+v", done)
			}
			if saved, err := accounts.LoadProfiles(s.Bench.Config.State); err != nil || len(saved) != 1 {
				t.Fatal("the sign-in finished in the terminal was not registered", err)
			}
		})
	}
}
