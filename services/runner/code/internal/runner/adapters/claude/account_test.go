package claude

import (
	"context"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// commandProcess runs a LoginCommand as a plain process, as a terminal would.
type commandProcess struct{ cmd *exec.Cmd }

func (p commandProcess) Wait(ctx context.Context) (int, error) {
	done := make(chan error, 1)
	go func() { done <- p.cmd.Wait() }()
	select {
	case err := <-done:
		if exit, ok := err.(*exec.ExitError); ok {
			return exit.ExitCode(), nil
		}
		return 0, err
	case <-ctx.Done():
		_ = p.cmd.Process.Kill()
		<-done
		return 0, ctx.Err()
	}
}
func (p commandProcess) Stop() error { return p.cmd.Process.Kill() }

// A sign-in that ends in another browser never reaches Claude's callback: it
// moves to Claude's own prompt in a terminal, and is confirmed as before.
func TestBrowserLoginMovesToClaudesOwnPromptInATerminal(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("Python native CLI fixture unavailable")
	}
	for _, mode := range []string{"pasted", "refused"} {
		t.Run(mode, func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "private account")
			if err := os.Mkdir(home, 0700); err != nil {
				t.Fatal(err)
			}
			binary := filepath.Join(t.TempDir(), "claude-fixture")
			source := `#!/usr/bin/env python3
import os,sys,json,subprocess,time
home=os.environ['CLAUDE_CONFIG_DIR']
assert os.path.realpath(os.getcwd())==os.path.realpath(home)
if sys.argv[1:]==['auth','login','--claudeai','--email=work@example.invalid']:
 if os.environ.get('BROWSER'):
  # Lazybox's background sign-in: the callback never comes.
  subprocess.run([os.environ['BROWSER'],'https://claude.com/cai/oauth/authorize?state=fixture&redirect_uri=http%3A%2F%2Flocalhost%3A54321%2Fcallback'],check=True)
  open(home+'/background-started','w').write('')
  time.sleep(60)
  open(home+'/background-saved','w').write('')
  sys.exit(0)
 assert not os.environ.get('LAZYBOX_LOGIN_URL_FILE')
 # Claude's prompt in the terminal: the person pasted the code.
 if os.environ['FIXTURE_MODE']=='refused':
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
			client, err := OpenAccount(ctx, binary, []string{"PATH=" + os.Getenv("PATH"), "CLAUDE_CONFIG_DIR=" + home, "FIXTURE_MODE=" + mode}, home)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			client.SuggestEmail("work@example.invalid")
			login, err := client.Login(ctx, accounts.BrowserSignIn)
			if err != nil {
				t.Fatal(err)
			}
			var ran accounts.LoginCommand
			err = client.MoveLoginToTerminal(ctx, func(command accounts.LoginCommand) (accounts.LoginProcess, error) {
				ran = command
				cmd := exec.Command(command.Program, command.Args...)
				cmd.Env, cmd.Dir = command.Env, command.Dir
				if err := cmd.Start(); err != nil {
					return nil, err
				}
				return commandProcess{cmd}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-client.done:
			default:
				t.Fatal("the background sign-in still runs beside the terminal")
			}
			if !filepath.IsAbs(ran.Program) || ran.Dir != home {
				t.Fatalf("sign-in command not in the private folder: %+v", ran)
			}
			for _, value := range ran.Env {
				if strings.HasPrefix(value, "BROWSER=") || strings.HasPrefix(value, "LAZYBOX_LOGIN_URL_FILE=") {
					t.Fatal("the terminal's Claude would hand its link to Lazybox, not the browser:", value)
				}
			}
			err = client.WaitLogin(ctx, login.ID)
			if (mode == "pasted") != (err == nil) {
				t.Fatalf("unexpected completion: %v", err)
			}
			if _, err := os.Stat(filepath.Join(home, "background-saved")); !os.IsNotExist(err) {
				t.Fatal("the stopped background sign-in saved a login")
			}
			if err = client.MoveLoginToTerminal(ctx, nil); err == nil {
				t.Fatal("a sign-in moved to a terminal twice")
			}
		})
	}
}
