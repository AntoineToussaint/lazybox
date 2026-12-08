package browser

import (
	"context"
	"net"
	"strings"
	"testing"
)

// corpDNS answers as a company resolver does: Zscaler's synthetic 100.64.0.0/10
// addresses, RFC 1918, and names nobody may approve.
func corpDNS(c *Config) {
	c.Resolve = func(_ context.Context, host string) ([]net.IP, error) {
		ip := map[string]string{"iam.corp.test": "100.64.1.12", "wiki.corp.test": "10.20.30.40", "metadata.corp.test": "169.254.169.254", "rebind.corp.test": "127.0.0.1"}[host]
		if ip == "" {
			ip = "93.184.216.34"
		}
		return []net.IP{net.ParseIP(ip)}, nil
	}
}

// Regression (2026-12-08): https://iam.newyorklife.com resolves to 100.64.1.12
// behind Zscaler and was refused before it loaded, with no way to approve it.
func TestAPrivateNetworkHostAsksOnceNamingItsAddressAndIsKept(t *testing.T) {
	m := newManager(t, corpDNS)
	// Even with every site allowed, a private-network host is the person's to approve.
	m.Control(context.Background(), alice, "browse_freely", "")
	done := make(chan error, 1)
	go func() {
		_, err := call(t, m, alice, "browser_navigate", map[string]string{"url": "https://iam.corp.test/identityiq", "reason": "Request access"})
		done <- err
	}()
	r := waitRequest(t, m, "conv-a")
	if r.Kind != "private_host" || r.Origin != "https://iam.corp.test" || r.Address != "100.64.1.12" || r.Reason != "Request access" {
		t.Fatalf("request %+v", r)
	}
	if _, err := m.Decide(r.ID, "once", ""); err == nil {
		t.Fatal("a private-network host was approved for one visit, which the service cannot honour")
	}
	if _, err := m.Decide(r.ID, "always", ""); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := m.Settings().PrivateHosts; len(got) != 1 || got[0] != "iam.corp.test" {
		t.Fatalf("private hosts %v", got)
	}
	// Kept: not asked again, and the service is told so on each connection.
	if _, err := call(t, m, alice, "browser_navigate", map[string]string{"url": "https://iam.corp.test/again"}); err != nil {
		t.Fatal(err)
	}
	if len(m.Pending("conv-a")) != 0 {
		t.Fatal("an approved host asked again")
	}
	m.mu.Lock()
	approved, other := m.privateHostLocked("IAM.corp.test."), m.privateHostLocked("wiki.corp.test")
	m.mu.Unlock()
	if !approved || other {
		t.Fatalf("approved=%v other=%v", approved, other)
	}
}

func TestAnUnapprovedPrivateNetworkHostStaysBlocked(t *testing.T) {
	m := newManager(t, corpDNS)
	m.Control(context.Background(), alice, "browse_freely", "")
	done := make(chan error, 1)
	go func() {
		_, err := call(t, m, alice, "browser_navigate", map[string]string{"url": "https://wiki.corp.test/"})
		done <- err
	}()
	r := waitRequest(t, m, "conv-a")
	if _, err := m.Decide(r.ID, "deny", "not this one"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil || !strings.Contains(err.Error(), "wiki.corp.test is on a private network (10.20.30.40) and the person did not allow it: not this one") {
		t.Fatalf("denial reached the agent as %v", err)
	}
	if len(m.Settings().PrivateHosts) != 0 {
		t.Fatal("a denied host was kept")
	}
	// Names that point at what nobody can approve raise no card: the service refuses them.
	for _, raw := range []string{"https://metadata.corp.test/", "https://rebind.corp.test/"} {
		if _, err := call(t, m, alice, "browser_navigate", map[string]string{"url": raw}); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if len(m.Pending("conv-a")) != 0 {
			t.Fatalf("%s asked the person", raw)
		}
	}
}

// A link or redirect the service asks about goes through the same gate.
func TestARedirectToAPrivateNetworkHostAsksToo(t *testing.T) {
	m := newManager(t, corpDNS)
	b := func() *conv { m.mu.Lock(); defer m.mu.Unlock(); return m.browserLocked(alice) }()
	u, _ := m.parseURL(context.Background(), "ws-1", "https://wiki.corp.test/x")
	done := make(chan error, 1)
	go func() { done <- m.privateGate(context.Background(), b, u, "") }()
	r := waitRequest(t, m, "conv-a")
	if r.Kind != "private_host" || r.Address != "10.20.30.40" {
		t.Fatalf("request %+v", r)
	}
	_, _ = m.Decide(r.ID, "deny", "")
	if err := <-done; err == nil {
		t.Fatal("a declined private-network host was let through")
	}
}

func TestPrivateHostsAreExactNames(t *testing.T) {
	for _, entry := range []string{"*.corp.test", "10.0.0.5", "100.64.1.12", "localhost", "app.localhost", "intranet", "iam.corp.test:8443", "[fd00::1]", "2130706433", ""} {
		if got, err := NormalizePrivateHost(entry); err == nil {
			t.Errorf("%q accepted as %q", entry, got)
		}
	}
	for entry, want := range map[string]string{"IAM.Corp.Test": "iam.corp.test", "https://iam.corp.test/identityiq/home.jsf": "iam.corp.test", "iam.corp.test.": "iam.corp.test"} {
		if got, err := NormalizePrivateHost(entry); err != nil || got != want {
			t.Errorf("%q normalized to %q, %v", entry, got, err)
		}
	}
	s := DefaultSettings()
	s.PrivateHosts = []string{"wiki.corp.test", "IAM.corp.test", "iam.corp.test"}
	if err := s.validate(); err != nil || len(s.PrivateHosts) != 2 || s.PrivateHosts[0] != "iam.corp.test" {
		t.Fatalf("%v %v", s.PrivateHosts, err)
	}
	s.PrivateHosts = []string{"*.corp.test"}
	if s.validate() == nil {
		t.Fatal("a wildcard private host was saved")
	}
	for ip, want := range map[string]bool{"100.64.1.12": true, "10.0.0.1": true, "192.168.1.1": true, "fd00::1": true, "198.18.0.9": true, "127.0.0.1": false, "169.254.169.254": false, "0.0.0.0": false, "224.0.0.1": false, "8.8.8.8": false, "::1": false, "fe80::1": false} {
		if got := approvablePrivateIP(net.ParseIP(ip)); got != want {
			t.Errorf("approvablePrivateIP(%s) = %v", ip, got)
		}
	}
}
