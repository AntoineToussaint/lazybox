package nativepush

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hpke"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/webpush"
)

func TestNativeRoundTrip(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	device, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sk, err := hpke.NewDHKEMPrivateKey(device)
	if err != nil {
		t.Fatal(err)
	}
	var payload []byte
	status := 204
	gateway := &Gateway{Runner: pub, Deliver: func(_ context.Context, token string, body []byte, collapse, urgency string, expires int64) int {
		if expires < time.Now().Unix()+3590 || expires > time.Now().Unix()+3600 || collapse != "opaque" || urgency != "high" {
			t.Error("lost options")
		}
		payload = body
		return status
	}}
	server := httptest.NewTLSServer(gateway)
	defer server.Close()
	c := &Client{server.URL, priv, server.Client()}
	register := func(token string) Target {
		_, ticket := c.Registration("phone")
		data, _ := json.Marshal(envelope{Signed: ticket, Token: strings.Repeat(token, 32)})
		post := func() *http.Response {
			resp, err := server.Client().Post(server.URL+"/register", "application/json", bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			return resp
		}
		resp := post()
		defer resp.Body.Close()
		target := Target{PublicKey: b64.EncodeToString(device.PublicKey().Bytes())}
		if json.NewDecoder(resp.Body).Decode(&target) != nil || target.Validate() != nil {
			t.Fatal("registration failed")
		}
		replay := post()
		replay.Body.Close()
		if replay.StatusCode != 429 {
			t.Fatal("replayed ticket")
		}
		return target
	}
	target := register("aa")
	plaintext := []byte(`{"title":"private conversation","kind":"approval","url":"/?view=remote&session=abc"}`)
	send := func(to Target) error {
		return c.Send(t.Context(), "phone", to, plaintext, webpush.Options{TTL: time.Hour, Topic: "opaque", Urgency: "high"})
	}
	if err := send(target); err != nil {
		t.Fatal(err)
	}
	var alert struct{ Signed string }
	if json.Unmarshal(payload, &alert) != nil || bytes.Contains(payload, []byte("private")) || !bytes.Contains(payload, []byte("Open Lazybox")) {
		t.Fatal("unsafe fallback")
	}
	signed, err := raw.DecodeString(alert.Signed)
	var m message
	if err != nil || len(signed) <= 64 || !ed25519.Verify(pub, signed[64:], signed[:64]) || json.Unmarshal(signed[64:], &m) != nil {
		t.Fatal("signature")
	}
	if m.Expires-m.At != 3600 {
		t.Fatal("expiry not signed")
	}
	for _, ttl := range []time.Duration{0, -time.Minute, time.Hour + time.Second} {
		invalid, _ := json.Marshal(envelope{Signed: c.sign(m, ttl)})
		resp, err := server.Client().Post(server.URL+"/send", "application/json", bytes.NewReader(invalid))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 403 {
			t.Fatalf("accepted invalid lifetime %s", ttl)
		}
	}
	opened, err := hpke.Open(sk, hpke.HKDFSHA256(), hpke.AES128GCM(), []byte(domain), m.Ciphertext)
	if err != nil || !bytes.Equal(opened, plaintext) {
		t.Fatal("decryption")
	}
	// Optional Apple SDK check, using only keys created in this test.
	if decoder := os.Getenv("LAZYBOX_TEST_ALERT_DECODER"); decoder != "" {
		fixture, _ := json.Marshal(map[string]any{"signed": alert.Signed, "keys": map[string]string{"secret": b64.EncodeToString(device.Bytes()), "runner": b64.EncodeToString(pub), "device": "phone"}})
		cmd := exec.CommandContext(t.Context(), decoder)
		cmd.Stdin = bytes.NewReader(fixture)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("Swift decoder: %v %s", err, out)
		}
	}
	rotated := register("bb")
	if !errors.Is(send(target), webpush.ErrGone) {
		t.Fatal("old handle accepted")
	}
	status = 410
	if !errors.Is(send(rotated), webpush.ErrGone) {
		t.Fatal("missing invalidation")
	}
	status = 204
	if !errors.Is(send(rotated), webpush.ErrGone) {
		t.Fatal("invalid handle reused")
	}
}
