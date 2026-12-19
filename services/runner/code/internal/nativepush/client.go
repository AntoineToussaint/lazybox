// Package nativepush delivers authenticated, device-encrypted alerts via an
// operator-configured gateway. The Runner never receives an Apple token.
package nativepush

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hpke"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/webpush"
)

const domain = "lazybox-push-v1"

var b64 = base64.StdEncoding
var raw = base64.RawURLEncoding
var unavailable = errors.New("native notification gateway unavailable")

type Target struct{ Handle, PublicKey string }

func (t Target) Validate() error {
	h, e := raw.DecodeString(t.Handle)
	key, err := b64.DecodeString(t.PublicKey)
	if e != nil || len(h) != 32 || err != nil || len(key) != 32 {
		return errors.New("invalid native subscription")
	}
	return nil
}

type Client struct {
	origin string
	key    ed25519.PrivateKey
	http   *http.Client
}

// Configured is fail-closed. Only the operator chooses the HTTPS destination.
func Configured() *Client {
	origin := os.Getenv("LAZYBOX_V2_PUSH_GATEWAY")
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || origin != "https://"+u.Host {
		return nil
	}
	seed, err := os.ReadFile(os.Getenv("LAZYBOX_V2_PUSH_SIGNING_SEED"))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil
	}
	return &Client{origin, ed25519.NewKeyFromSeed(seed), &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

type message struct {
	Purpose, Device, Nonce    string
	At, Expires               int64
	Handle, Collapse, Urgency string
	Ciphertext                []byte
}

func (c *Client) sign(m message, ttl time.Duration) string {
	m.At = time.Now().Unix()
	if m.Purpose == "send" {
		m.Expires = m.At + int64(ttl/time.Second)
	}
	m.Nonce = rand.Text()
	body, _ := json.Marshal(m)
	return raw.EncodeToString(append(ed25519.Sign(c.key, body), body...))
}
func (c *Client) Registration(device string) (string, string) {
	if c == nil {
		return "", ""
	}
	id := sha256.Sum256([]byte(device))
	return b64.EncodeToString(c.key.Public().(ed25519.PublicKey)), c.sign(message{Purpose: "register", Device: raw.EncodeToString(id[:])}, 0)
}

func (c *Client) Send(ctx context.Context, device string, t Target, payload []byte, o webpush.Options) error {
	if c == nil {
		return unavailable
	}
	key, err := b64.DecodeString(t.PublicKey)
	if err != nil {
		return unavailable
	}
	pub, err := ecdh.X25519().NewPublicKey(key)
	if err != nil {
		return unavailable
	}
	pk, err := hpke.NewDHKEMPublicKey(pub)
	if err != nil {
		return unavailable
	}
	encrypted, err := hpke.Seal(pk, hpke.HKDFSHA256(), hpke.AES128GCM(), []byte(domain), payload)
	if err != nil {
		return unavailable
	}
	id := sha256.Sum256([]byte(device))
	signed := c.sign(message{Purpose: "send", Device: raw.EncodeToString(id[:]), Handle: t.Handle, Collapse: o.Topic, Urgency: o.Urgency, Ciphertext: encrypted}, o.TTL)
	body, _ := json.Marshal(envelope{Signed: signed})
	req, err := http.NewRequestWithContext(ctx, "POST", c.origin+"/send", bytes.NewReader(body))
	if err != nil {
		return unavailable
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return unavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == 410 {
		return webpush.ErrGone
	}
	if resp.StatusCode != 204 {
		return unavailable
	}
	return nil
}
