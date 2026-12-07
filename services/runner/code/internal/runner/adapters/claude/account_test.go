package claude

import (
	"bytes"
	"context"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNativeBrowserLoginUsesPrivateStoreAndConfirmsSavedIdentity(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("Python native CLI fixture unavailable")
	}
	for _, mode := range []string{"success", "wrong-store", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "private account")
			if err := os.Mkdir(home, 0700); err != nil {
				t.Fatal(err)
			}
			binary := filepath.Join(t.TempDir(), "claude-fixture")
			source := `#!/usr/bin/env python3
import os,sys,json,subprocess,shlex,time
home=os.environ['CLAUDE_CONFIG_DIR']
assert os.path.realpath(os.getcwd())==os.path.realpath(home)
assert not os.environ.get('DISABLE_LOGIN_COMMAND')
if sys.argv[1:]==['auth','login','--claudeai','--email=work@example.invalid']:
 subprocess.run([os.environ['BROWSER']]+['https://claude.com/cai/oauth/authorize?state=fixture&redirect_uri=http%3A%2F%2Flocalhost%3A54321%2Fcallback'],check=True)
 if os.environ['FIXTURE_MODE']=='cancel':time.sleep(60)
 time.sleep(.2)
 open(home+'/fixture-auth','w').write('fixture-private-login')
elif sys.argv[1:]==['auth','status']:
 if not os.path.isfile(home+'/fixture-auth'):
  print(json.dumps({'loggedIn':False}));sys.exit(1)
 print(json.dumps({'loggedIn':True,'authMethod':'claude.ai','configDirectory':'/wrong' if os.environ['FIXTURE_MODE']=='wrong-store' else home,'email':'work@example.invalid'}))
elif sys.argv[1:]==['auth','logout']:
 assert not os.environ.get('DISABLE_LOGOUT_COMMAND')
 if os.path.exists(home+'/keep-login'):sys.exit(0)
 os.remove(home+'/fixture-auth')
 sys.exit(1) # removed here; the server did not confirm the revocation
else:raise Exception('unexpected CLI command')
`
			if err := os.WriteFile(binary, []byte(source), 0700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			client, err := OpenAccount(ctx, binary, []string{"PATH=" + os.Getenv("PATH"), "CLAUDE_CONFIG_DIR=" + home, "DISABLE_LOGIN_COMMAND=1", "DISABLE_LOGOUT_COMMAND=1", "FIXTURE_MODE=" + mode}, home)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			client.SuggestEmail("work@example.invalid")
			login, err := client.Login(ctx, accounts.BrowserSignIn)
			if err != nil || !strings.HasPrefix(login.URL, "https://claude.com/") || login.Code != "" {
				t.Fatal("missing browser callback URL", err)
			}
			if mode == "cancel" {
				if err = client.Close(); err != nil {
					t.Fatal(err)
				}
				return
			}
			err = client.WaitLogin(ctx, login.ID)
			if (mode == "success") != (err == nil) {
				t.Fatalf("unexpected completion: %v", err)
			}
			if mode == "success" {
				if email, signedIn, err := client.SignedInAccount(ctx); err != nil || !signedIn || email != "work@example.invalid" {
					t.Fatal("signed-in account not reported", email, err)
				}
				keep := filepath.Join(home, "keep-login")
				if err = os.WriteFile(keep, nil, 0600); err != nil {
					t.Fatal(err)
				}
				if client.SignOut(ctx) == nil {
					t.Fatal("a login that is still there was reported signed out")
				}
				if err = os.Remove(keep); err != nil {
					t.Fatal(err)
				}
				if err = client.SignOut(ctx); err != nil {
					t.Fatal(err)
				}
				if _, err = os.Stat(filepath.Join(home, "fixture-auth")); !os.IsNotExist(err) {
					t.Fatal("sign-out left the login", err)
				}
			}
			client.Close()
			paths, _ := filepath.Glob(filepath.Join(home, ".login-*"))
			if len(paths) != 0 {
				t.Fatal("temporary OAuth URL retained")
			}
		})
	}
}
func TestInstalledClaudeBrowserHandoffWithoutAuthentication(t *testing.T) {
	if os.Getenv("LAZYBOX_V2_NATIVE_AUTH_CHECK") != "1" {
		t.Skip("explicit installed CLI pre-auth check")
	}
	binary := os.Getenv("LAZYBOX_V2_CLAUDE_BINARY")
	if binary == "" {
		t.Fatal("explicit native binary required")
	}
	home := filepath.Join(t.TempDir(), "private account")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := OpenAccount(ctx, binary, []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "CLAUDE_CONFIG_DIR=" + home, "DISABLE_AUTOUPDATER=1"}, home)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	login, err := client.Login(ctx, accounts.BrowserSignIn)
	if err != nil {
		t.Fatal(err)
	}
	if login.URL == "" || login.Code != "" {
		t.Fatal("browser callback not available")
	}
	// No browser is opened, no credentials submitted, and no model runs.
	if err = client.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestNativeManagedSubscriptionUsage(t *testing.T) {
	if os.Getenv("LAZYBOX_V2_NATIVE_USAGE_CHECK") != "1" {
		t.Skip("explicit read-only saved subscription usage check")
	}
	profiles, err := accounts.LoadProfiles(os.Getenv("LAZYBOX_V2_USAGE_STATE"))
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, profile := range profiles {
		if profile.Provider != "claude" {
			continue
		}
		count++
		env, err := accounts.Resolve(profile, os.Environ())
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		observation, err := ReadUsage(ctx, "", os.Getenv("LAZYBOX_V2_WORKER"), "", env, profile.Home)
		cancel()
		if err != nil {
			t.Fatalf("account %d: %v", count, err)
		}
		t.Logf("account %d: plan=%s state=%s windows=%+v", count, observation.Plan, observation.State, observation.Windows)
	}
	if count == 0 {
		t.Fatal("no managed Claude accounts")
	}
}

// typedProcess is a sign-in command in a terminal the test reads and types
// in: its output, and a pipe for what the person types.
type typedProcess struct {
	cmd    *exec.Cmd
	typed  io.WriteCloser
	output *bytes.Buffer
	mu     *sync.Mutex
	done   chan struct{}
}

func (p typedProcess) Wait(ctx context.Context) (int, error) {
	select {
	case <-p.done:
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	return p.cmd.ProcessState.ExitCode(), nil
}
func (p typedProcess) Stop() error      { return p.cmd.Process.Kill() }
func (p typedProcess) Terminal() string { return "sign-in-terminal" }
func (p typedProcess) read() string     { p.mu.Lock(); defer p.mu.Unlock(); return p.output.String() }

type lockedWriter struct {
	mu *sync.Mutex
	b  *bytes.Buffer
}

func (w lockedWriter) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(data)
}

// Claude's sign-in runs in the terminal it is launched in, from its start:
// the code its page shows for that attempt, typed at its prompt there,
// completes it. A code from another attempt does not.
func TestSignInRunsInItsTerminalAndTakesThatAttemptsCode(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("Python native CLI fixture unavailable")
	}
	for _, mode := range []string{"this attempt's code", "another attempt's code", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "private account")
			if err := os.Mkdir(home, 0700); err != nil {
				t.Fatal(err)
			}
			binary := filepath.Join(t.TempDir(), "claude-fixture")
			// Each attempt has its own state; only the code for it signs in.
			source := `#!/usr/bin/env python3
import os,sys,json,subprocess,secrets
home=os.environ['CLAUDE_CONFIG_DIR']
assert os.path.realpath(os.getcwd())==os.path.realpath(home)
if sys.argv[1:]==['auth','login','--claudeai','--email=work@example.invalid']:
 state=secrets.token_hex(8)
 subprocess.run([os.environ['BROWSER'],'https://claude.com/cai/oauth/authorize?state='+state+'&redirect_uri=http%3A%2F%2Flocalhost%3A54321%2Fcallback'],check=True)
 print("If the browser didn't open, visit:\nhttps://claude.ai/oauth/authorize?state="+state,flush=True)
 code=input('Paste code here if prompted > ').strip()
 if code!='code-for-'+state:
  print("That code wasn't accepted.");sys.exit(1)
 open(home+'/fixture-auth','w').write('fixture-private-login')
elif sys.argv[1:]==['auth','status']:
 if not os.path.isfile(home+'/fixture-auth'):
  print(json.dumps({'loggedIn':False}));sys.exit(1)
 print(json.dumps({'loggedIn':True,'authMethod':'claude.ai','configDirectory':home,'email':'work@example.invalid'}))
else:raise Exception('unexpected CLI command')
`
			if err := os.WriteFile(binary, []byte(source), 0700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			client, err := OpenAccount(ctx, binary, []string{"PATH=" + os.Getenv("PATH"), "CLAUDE_CONFIG_DIR=" + home}, home)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			client.SuggestEmail("work@example.invalid")
			var terminal typedProcess
			var ran accounts.LoginCommand
			client.RunInTerminal(func(command accounts.LoginCommand) (accounts.LoginProcess, error) {
				ran = command
				cmd := exec.Command(command.Program, command.Args...)
				cmd.Env, cmd.Dir = command.Env, command.Dir
				mu, output := &sync.Mutex{}, &bytes.Buffer{}
				cmd.Stdout = lockedWriter{mu, output}
				typed, err := cmd.StdinPipe()
				if err != nil {
					return nil, err
				}
				if err = cmd.Start(); err != nil {
					return nil, err
				}
				terminal = typedProcess{cmd: cmd, typed: typed, output: output, mu: mu, done: make(chan struct{})}
				go func() { _ = cmd.Wait(); close(terminal.done) }()
				return terminal, nil
			})
			login, err := client.Login(ctx, accounts.BrowserSignIn)
			if err != nil {
				t.Fatal(err)
			}
			if login.Terminal != "sign-in-terminal" || !strings.HasPrefix(login.URL, "https://claude.com/") {
				t.Fatalf("the sign-in does not say where it runs: %+v", login)
			}
			if !filepath.IsAbs(ran.Program) || ran.Dir != home {
				t.Fatalf("sign-in command not in the private folder: %+v", ran)
			}
			if mode == "cancelled" {
				if err = client.CancelLogin(ctx, login.ID); err != nil {
					t.Fatal(err)
				}
				if terminal.cmd.ProcessState == nil {
					t.Fatal("cancelling left Claude's sign-in running")
				}
				return
			}
			// What the person reads on the page this attempt's link opens.
			var state string
			for end := time.Now().Add(5 * time.Second); state == ""; time.Sleep(10 * time.Millisecond) {
				if _, after, ok := strings.Cut(terminal.read(), "authorize?state="); ok {
					state, _, _ = strings.Cut(after, "\n")
				}
				if time.Now().After(end) {
					t.Fatal("the terminal never showed the attempt's link")
				}
			}
			code := "code-for-" + state
			if mode == "another attempt's code" {
				code = "code-for-an-earlier-attempt"
			}
			if _, err = io.WriteString(terminal.typed, code+"\n"); err != nil {
				t.Fatal(err)
			}
			err = client.WaitLogin(ctx, login.ID)
			if (mode == "this attempt's code") != (err == nil) {
				t.Fatalf("unexpected completion: %v", err)
			}
		})
	}
}
