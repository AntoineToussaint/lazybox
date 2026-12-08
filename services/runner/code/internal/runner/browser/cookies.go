package browser

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Importing a site's cookies from the person's own browser (BROWSER.md,
// "Sign-ins from your browser"). The agent browser never reads the person's
// browser on its own: an agent asks for one site, the person approves that
// site on a card, and only then are that site's cookies read, decrypted and
// copied into the workspace's profile. The agent is told how many, never
// their values.

// CookieSource is one Chromium-family browser of the person's.
type CookieSource struct {
	// Name as the person knows it: Chrome, Microsoft Edge.
	Name string
	// Dir holds its profiles (Default, Profile 1, …).
	Dir string
	// KeychainService and KeychainAccount name the secret its cookies are
	// encrypted with (macOS: "Chrome Safe Storage" / "Chrome").
	KeychainService, KeychainAccount string
}

// Cookie is one cookie as the browser service sets it.
type Cookie struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Domain   string  `json:"domain"`
	Path     string  `json:"path"`
	Expires  float64 `json:"expires"`
	HTTPOnly bool    `json:"httpOnly"`
	Secure   bool    `json:"secure"`
	SameSite string  `json:"sameSite,omitempty"`
}

// defaultCookieSources are the browsers whose cookie store this Runner can
// read: Chromium-family browsers on macOS. Safari keeps its cookies behind
// Full Disk Access and Firefox in another format; neither is read.
func defaultCookieSources() []CookieSource {
	if runtime.GOOS != "darwin" {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	support := filepath.Join(home, "Library", "Application Support")
	return []CookieSource{
		{"Chrome", filepath.Join(support, "Google", "Chrome"), "Chrome Safe Storage", "Chrome"},
		{"Microsoft Edge", filepath.Join(support, "Microsoft Edge"), "Microsoft Edge Safe Storage", "Microsoft Edge"},
		{"Brave", filepath.Join(support, "BraveSoftware", "Brave-Browser"), "Brave Safe Storage", "Brave"},
		{"Chromium", filepath.Join(support, "Chromium"), "Chromium Safe Storage", "Chromium"},
	}
}

// keychainSecret reads a browser's cookie secret from the macOS keychain. The
// keychain asks the person itself the first time.
func keychainSecret(ctx context.Context, service, account string) (string, error) {
	tool, err := exec.LookPath("security")
	if err != nil {
		return "", errors.New("this computer has no keychain tool to unlock the browser's cookies")
	}
	out, err := exec.CommandContext(ctx, tool, "find-generic-password", "-w", "-s", service, "-a", account).Output()
	if err != nil {
		return "", fmt.Errorf("the keychain did not release %q (denied, or not found)", service)
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

// cookieHosts are the host_key values whose cookies a page on host receives:
// the host itself and each parent domain as a domain cookie, down to two
// labels (a registrable domain at the shortest; no browser stores a cookie
// for a bare suffix).
func cookieHosts(host string) []string {
	out := []string{host, "." + host}
	labels := strings.Split(host, ".")
	for i := 1; i+2 <= len(labels); i++ {
		out = append(out, "."+strings.Join(labels[i:], "."))
	}
	return out
}

// storedCookie is a row of a browser's cookie store, still encrypted.
type storedCookie struct {
	Cookie
	encrypted []byte
	accessed  int64
}

// cookieStore is the cookies one browser profile holds for a host.
type cookieStore struct {
	source  CookieSource
	profile string
	// version is the store's schema version: from 24 a decrypted value starts
	// with a digest of its host.
	version int
	cookies []storedCookie
	latest  int64
}

// label is how the card names the store: "Chrome", or "Chrome (Profile 2)".
func (s cookieStore) label() string {
	if s.profile == "Default" {
		return s.source.Name
	}
	return s.source.Name + " (" + s.profile + ")"
}

// findCookies returns the profile holding the most recently used cookies for
// host, among the person's browsers; nil when none has any. Nothing is
// decrypted and the keychain is not touched.
func findCookies(ctx context.Context, sources []CookieSource, host string, now time.Time) (*cookieStore, error) {
	var best *cookieStore
	for _, source := range sources {
		entries, err := os.ReadDir(source.Dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() || (entry.Name() != "Default" && !strings.HasPrefix(entry.Name(), "Profile ")) {
				continue
			}
			for _, db := range []string{filepath.Join(source.Dir, entry.Name(), "Network", "Cookies"), filepath.Join(source.Dir, entry.Name(), "Cookies")} {
				if _, err := os.Stat(db); err != nil {
					continue
				}
				store, err := readCookieStore(ctx, db, host, now)
				if err != nil {
					return nil, fmt.Errorf("%s's cookies could not be read: %w", source.Name, err)
				}
				store.source, store.profile = source, entry.Name()
				if len(store.cookies) > 0 && (best == nil || store.latest > best.latest) {
					best = store
				}
				break
			}
		}
	}
	return best, nil
}

// readCookieStore reads host's unexpired cookies from a copy of the store: the
// browser holds the original open, and nothing of the person's is written to.
func readCookieStore(ctx context.Context, path, host string, now time.Time) (*cookieStore, error) {
	dir, err := os.MkdirTemp("", "lazybox-cookies-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	copied := filepath.Join(dir, "Cookies")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err = copyPrivate(path+suffix, copied+suffix); err != nil && (suffix == "" || !errors.Is(err, os.ErrNotExist)) {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", copied)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	store := &cookieStore{}
	_ = db.QueryRowContext(ctx, `SELECT CAST(value AS INTEGER) FROM meta WHERE key = 'version'`).Scan(&store.version)
	hosts := cookieHosts(host)
	args := make([]any, len(hosts))
	for i, h := range hosts {
		args[i] = h
	}
	rows, err := db.QueryContext(ctx, `SELECT host_key, name, value, encrypted_value, path, expires_utc, is_secure, is_httponly, samesite, last_access_utc FROM cookies WHERE host_key IN (?`+strings.Repeat(",?", len(hosts)-1)+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c storedCookie
		var expires int64
		var sameSite int
		if err = rows.Scan(&c.Domain, &c.Name, &c.Value, &c.encrypted, &c.Path, &expires, &c.Secure, &c.HTTPOnly, &sameSite, &c.accessed); err != nil {
			return nil, err
		}
		// Chromium counts microseconds from 1601; 0 is a session cookie.
		c.Expires = -1
		if expires != 0 {
			c.Expires = float64(expires)/1e6 - 11644473600
			if c.Expires <= float64(now.Unix()) {
				continue
			}
		}
		c.SameSite = map[int]string{0: "None", 1: "Lax", 2: "Strict"}[sameSite]
		store.cookies = append(store.cookies, c)
		store.latest = max(store.latest, c.accessed)
	}
	return store, rows.Err()
}

func copyPrivate(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// decrypt returns the store's cookies with their values in the clear, given
// the browser's keychain secret. A cookie that does not decrypt is left out.
func (s *cookieStore) decrypt(secret string) []Cookie {
	// Chromium on macOS: AES-128-CBC, the key stretched from the keychain secret.
	key, _ := pbkdf2.Key(sha1.New, secret, []byte("saltysalt"), 1003, 16)
	block, _ := aes.NewCipher(key)
	out := []Cookie{}
	for _, c := range s.cookies {
		if len(c.encrypted) > 0 {
			value, ok := decryptCookie(block, c.encrypted, s.version)
			if !ok {
				continue
			}
			c.Value = value
		}
		out = append(out, c.Cookie)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Domain+out[i].Name < out[j].Domain+out[j].Name })
	return out
}

func decryptCookie(block cipher.Block, data []byte, version int) (string, bool) {
	if block == nil || len(data) < 3 || string(data[:3]) != "v10" {
		return "", false
	}
	data = data[3:]
	if len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return "", false
	}
	plain := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, []byte(strings.Repeat(" ", aes.BlockSize))).CryptBlocks(plain, data)
	pad := int(plain[len(plain)-1])
	if pad < 1 || pad > aes.BlockSize || pad > len(plain) {
		return "", false
	}
	for _, b := range plain[len(plain)-pad:] {
		if int(b) != pad {
			return "", false
		}
	}
	plain = plain[:len(plain)-pad]
	if version >= 24 {
		// The value follows a SHA-256 of its host.
		if len(plain) < 32 {
			return "", false
		}
		plain = plain[32:]
	}
	return string(plain), true
}

// importCookies is browser_import_cookies: the person's sign-in on one site,
// copied from their browser into the agent's, if they approve.
func (m *Manager) importCookies(ctx context.Context, b *conv, raw, reason string) (string, error) {
	m.mu.Lock()
	workspace, current := b.workspace, b.page.URL
	m.mu.Unlock()
	if strings.TrimSpace(raw) == "" {
		raw = current
	}
	if raw == "" || raw == "about:blank" {
		return "", errors.New("name the site: pass its url, or open its page first")
	}
	u, err := m.parseURL(ctx, workspace, raw)
	if err != nil {
		return "", err
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if isLoopbackName(host) {
		return "", errors.New("a workspace preview has no sign-in of the person's to import")
	}
	sources := m.cfg.CookieSources()
	if len(sources) == 0 {
		return "", errors.New("importing cookies is not available on this computer. Ask the person to take over the browser and sign in")
	}
	store, err := findCookies(ctx, sources, host, m.cfg.Now())
	if err != nil {
		return "", err
	}
	if store == nil {
		names := make([]string, len(sources))
		for i, s := range sources {
			names[i] = s.Name
		}
		return fmt.Sprintf("The person's browsers (%s) hold no cookies for %s. Ask them to take over the browser and sign in.", strings.Join(names, ", "), host), nil
	}
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) > 500 {
		reason = string([]rune(reason)[:500])
	}
	m.mu.Lock()
	standing := b.cookieSites[Site(u)]
	m.mu.Unlock()
	a := answer{allow: standing}
	if !standing {
		a = m.ask(ctx, b, Request{Kind: "cookies", URL: u.String(), Origin: Origin(u), Reason: reason, Source: store.label()})
	}
	if !a.allow {
		msg := "the person did not allow importing their cookies for " + host
		if a.reason != "" {
			msg += ": " + a.reason
		}
		return "", errors.New(msg)
	}
	unlock, cancel := context.WithTimeout(ctx, keychainTimeout)
	defer cancel()
	secret, err := m.cfg.KeychainSecret(unlock, store.source.KeychainService, store.source.KeychainAccount)
	if err != nil {
		return "", err
	}
	cookies := store.decrypt(secret)
	if len(cookies) == 0 {
		return "", fmt.Errorf("%s's cookies for %s could not be decrypted. Ask the person to take over the browser and sign in", store.source.Name, host)
	}
	if err = m.ensureOpen(ctx, b); err != nil {
		return "", err
	}
	m.mu.Lock()
	p := m.proc
	m.mu.Unlock()
	if p == nil {
		return "", errors.New("the browser closed; open it again with browser_open")
	}
	call, cancelCall := context.WithTimeout(ctx, actTimeout)
	defer cancelCall()
	if _, err = p.Call(call, "add_cookies", map[string]any{"browser": b.id, "cookies": cookies}); err != nil {
		return "", err
	}
	summary := fmt.Sprintf("Imported %d cookies for %s from %s", len(cookies), host, store.label())
	m.mu.Lock()
	m.logLocked(b, Action{Kind: "site", Actor: "person", Summary: summary, URL: u.String(), Status: "done"})
	m.mu.Unlock()
	return summary + ". Navigate to the site (or reload) to use the person's sign-in. If it still asks to sign in, the sign-in lives on another site (a company single sign-on page): import that site's cookies too, or ask the person to take over.", nil
}

// keychainTimeout bounds the wait for the person to unlock the keychain.
const keychainTimeout = 2 * time.Minute
