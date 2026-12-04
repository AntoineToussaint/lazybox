package browser

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFillLoginDuringTakeover(t *testing.T) {
	m := newManager(t)
	openAllowedOnce(t, m)
	dir := t.TempDir()
	t.Setenv("TEST_OP_CALLS", filepath.Join(dir, "calls"))
	fake := `#!/bin/sh
echo read >> "$TEST_OP_CALLS"
[ "$1" = item ] && [ "$2" = get ] && [ "$3" = abcdefghijklmnopqrstuvwxyz ] && [ -z "$OP_SERVICE_ACCOUNT_TOKEN" ] || exit 1
echo '{"category":"LOGIN","id":"abcdefghijklmnopqrstuvwxyz","urls":[{"href":"https://docs.example/account"}],"fields":[{"purpose":"PASSWORD","value":"fixture-only"}]}'
`
	if err := os.WriteFile(filepath.Join(dir, "op"), []byte(fake), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "test")
	ctx := context.Background()
	const request = `{"origin":"https://docs.example","item":"abcdefghijklmnopqrstuvwxyz","field":"password"}`
	allowed := func() bool { return true }
	if _, err := m.FillLogin(ctx, alice.Conversation, request, allowed); err == nil {
		t.Fatal("filled under agent control")
	}
	if _, err := m.Control(ctx, alice, "take_over", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := m.FillLogin(ctx, alice.Conversation, request, func() bool { return false }); err == nil {
		t.Fatal("filled with grant revoked")
	}
	for _, decision := range []string{"deny", "once", "deny"} {
		result := make(chan error, 1)
		go func() { _, err := m.FillLogin(ctx, alice.Conversation, request, allowed); result <- err }()
		r := waitRequest(t, m, alice.Conversation)
		if r.Kind != "login_fill" || r.Origin != "https://docs.example" || !strings.Contains(r.Reason, "password from 1Password item abcdefghijklmnopqrstuvwxyz") {
			t.Fatalf("unexpected approval: %+v", r)
		}
		if _, err := m.Decide(r.ID, "workspace", ""); err == nil {
			t.Fatal("accepted standing approval")
		}
		if _, err := m.Decide(r.ID, decision, ""); err != nil {
			t.Fatal(err)
		}
		if err := <-result; (err == nil) != (decision == "once") {
			t.Fatalf("%s: %v", decision, err)
		}
	}
	reads, err := os.ReadFile(filepath.Join(dir, "calls"))
	if err != nil || string(reads) != "read\n" {
		t.Fatalf("vault calls: %q, %v", reads, err)
	}
}

func TestMatchingLoginRequiresExactSavedHTTPSOrigin(t *testing.T) {
	raw := []byte(`{"id":"id","category":"LOGIN","urls":[{"href":"https://docs.example:444/path"}],"fields":[{"purpose":"PASSWORD","value":"fixture-only"}]}`)
	for _, origin := range []string{"https://docs.example", "http://docs.example:444", "https://sub.docs.example:444"} {
		if _, err := matchingLogin(raw, fillRequest{"id", origin, "password"}); err == nil {
			t.Errorf("accepted %s", origin)
		}
	}
}
