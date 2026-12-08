package browser

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const chromeSecret = "fixture-keychain-secret"

// sealCookie encrypts a value as Chromium does on macOS (store version 24:
// the value follows a digest of its host).
func sealCookie(t *testing.T, host, value string) []byte {
	t.Helper()
	key, err := pbkdf2.Key(sha1.New, chromeSecret, []byte("saltysalt"), 1003, 16)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := aes.NewCipher(key)
	digest := sha256.Sum256([]byte(host))
	plain := append(digest[:], value...)
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	plain = append(plain, bytes.Repeat([]byte{byte(pad)}, pad)...)
	out := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, []byte(strings.Repeat(" ", aes.BlockSize))).CryptBlocks(out, plain)
	return append([]byte("v10"), out...)
}

// chromeProfile writes a browser's cookie store holding rows, and returns its source.
func chromeProfile(t *testing.T, rows [][]any) CookieSource {
	t.Helper()
	dir := t.TempDir()
	network := filepath.Join(dir, "Default", "Network")
	if err := os.MkdirAll(network, 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(network, "Cookies"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		`CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT)`, `INSERT INTO meta VALUES ('version', '24')`,
		`CREATE TABLE cookies (host_key TEXT, name TEXT, value TEXT, encrypted_value BLOB, path TEXT, expires_utc INTEGER, is_secure INTEGER, is_httponly INTEGER, samesite INTEGER, last_access_utc INTEGER)`,
	} {
		if _, err = db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range rows {
		if _, err = db.Exec(`INSERT INTO cookies VALUES (?, ?, '', ?, '/', ?, 1, 1, 1, 1)`, row...); err != nil {
			t.Fatal(err)
		}
	}
	return CookieSource{Name: "Chrome", Dir: dir, KeychainService: "Chrome Safe Storage", KeychainAccount: "Chrome"}
}

func chromiumTime(at time.Time) int64 { return (at.Unix() + 11644473600) * 1e6 }

func TestImportingCookiesAsksForOneSiteAndCopiesOnlyItsCookies(t *testing.T) {
	later, past := chromiumTime(time.Now().Add(time.Hour)), chromiumTime(time.Now().Add(-time.Hour))
	source := chromeProfile(t, [][]any{
		{"iam.corp.test", "JSESSIONID", sealCookie(t, "iam.corp.test", "session-secret"), 0},
		{".corp.test", "sso", sealCookie(t, ".corp.test", "sso-secret"), later},
		{"iam.corp.test", "stale", sealCookie(t, "iam.corp.test", "old-secret"), past},
		{"mail.corp.test", "mail", sealCookie(t, "mail.corp.test", "mail-secret"), later},
		{".bank.test", "bank", sealCookie(t, ".bank.test", "bank-secret"), later},
		{".test", "suffix", sealCookie(t, ".test", "suffix-secret"), later},
	})
	unlocked, given := 0, filepath.Join(t.TempDir(), "given.json")
	m := newManager(t, func(c *Config) {
		// The fake service writes here what it was told to set.
		c.Env = append(c.Env, "LAZYBOX_FAKE_COOKIES="+given)
		c.CookieSources = func() []CookieSource { return []CookieSource{source} }
		c.KeychainSecret = func(_ context.Context, service, account string) (string, error) {
			unlocked++
			if service != "Chrome Safe Storage" || account != "Chrome" {
				t.Errorf("keychain asked for %s/%s", service, account)
			}
			return chromeSecret, nil
		}
	})
	m.Control(context.Background(), alice, "browse_freely", "")
	if _, err := call(t, m, alice, "browser_navigate", map[string]string{"url": "https://iam.corp.test/login"}); err != nil {
		t.Fatal(err)
	}
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	importCookies := func(args map[string]string) {
		go func() {
			r, err := call(t, m, alice, "browser_import_cookies", args)
			done <- result{r.Text, err}
		}()
	}
	// Declined: the keychain is never asked, nothing reaches the browser.
	importCookies(map[string]string{"reason": "Sign in as you"})
	r := waitRequest(t, m, "conv-a")
	if r.Kind != "cookies" || r.Origin != "https://iam.corp.test" || r.Source != "Chrome" || r.Reason != "Sign in as you" {
		t.Fatalf("request %+v", r)
	}
	if _, err := m.Decide(r.ID, "deny", "sign in yourself"); err != nil {
		t.Fatal(err)
	}
	if got := <-done; got.err == nil || !strings.Contains(got.err.Error(), "did not allow importing their cookies for iam.corp.test: sign in yourself") || unlocked != 0 {
		t.Fatalf("denial: %v, keychain read %d times", got.err, unlocked)
	}
	// Approved: this site's cookies and its parent domain's, unexpired, decrypted.
	importCookies(nil)
	r = waitRequest(t, m, "conv-a")
	if _, err := m.Decide(r.ID, "once", ""); err != nil {
		t.Fatal(err)
	}
	got := <-done
	if got.err != nil || !strings.Contains(got.text, "Imported 2 cookies for iam.corp.test from Chrome") {
		t.Fatalf("import: %q, %v", got.text, got.err)
	}
	if strings.Contains(got.text, "secret") {
		t.Fatalf("the agent was shown cookie values: %q", got.text)
	}
	data, err := os.ReadFile(given)
	if err != nil {
		t.Fatal(err)
	}
	set := string(data)
	for _, want := range []string{`"name":"JSESSIONID"`, `"value":"session-secret"`, `"domain":"iam.corp.test"`, `"name":"sso"`, `"value":"sso-secret"`, `"domain":".corp.test"`, `"sameSite":"Lax"`, `"expires":-1`} {
		if !strings.Contains(set, want) {
			t.Errorf("the browser was not given %s: %s", want, set)
		}
	}
	for _, other := range []string{"stale", "mail", "bank", "suffix"} {
		if strings.Contains(set, `"name":"`+other+`"`) {
			t.Errorf("the browser was given the cookie %q, which is not this site's", other)
		}
	}
	// A site the person's browser has no cookies for: no card, and the agent is told what to do.
	out, err := call(t, m, alice, "browser_import_cookies", map[string]string{"url": "https://unknown.example/"})
	if err != nil || !strings.Contains(out.Text, "hold no cookies for unknown.example") || len(m.Pending("conv-a")) != 0 {
		t.Fatalf("%q %v", out.Text, err)
	}
	// "Once" covered one import: the next asks again. "For this conversation" ends the asking for that site.
	importCookies(nil)
	r = waitRequest(t, m, "conv-a")
	if _, err = m.Decide(r.ID, "conversation", ""); err != nil {
		t.Fatal(err)
	}
	if got = <-done; got.err != nil {
		t.Fatal(got.err)
	}
	if out, err = call(t, m, alice, "browser_import_cookies", nil); err != nil || !strings.Contains(out.Text, "Imported 2 cookies") || len(m.Pending("conv-a")) != 0 {
		t.Fatalf("standing approval: %q %v", out.Text, err)
	}
	reader := alice
	reader.Permission = "read-only"
	if _, err = call(t, m, reader, "browser_import_cookies", nil); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("read-only import: %v", err)
	}
}

func TestCookiesThatDoNotDecryptAreNotImported(t *testing.T) {
	source := chromeProfile(t, [][]any{{"iam.corp.test", "JSESSIONID", sealCookie(t, "iam.corp.test", "session-secret"), 0}})
	store, err := findCookies(context.Background(), []CookieSource{source}, "iam.corp.test", time.Now())
	if err != nil || store == nil || store.label() != "Chrome" {
		t.Fatalf("%+v %v", store, err)
	}
	if got := store.decrypt("the wrong secret"); len(got) != 0 {
		t.Fatalf("a wrong secret gave %+v", got)
	}
	if got := store.decrypt(chromeSecret); len(got) != 1 || got[0].Value != "session-secret" {
		t.Fatalf("%+v", got)
	}
	if hosts := cookieHosts("a.b.corp.test"); strings.Join(hosts, " ") != "a.b.corp.test .a.b.corp.test .b.corp.test .corp.test" {
		t.Fatalf("%v", hosts)
	}
}
