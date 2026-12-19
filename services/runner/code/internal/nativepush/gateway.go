package nativepush

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"
)

type envelope struct{ Signed, Token string }
type registration struct {
	handle, token string
	recent        []time.Time
}

// Gateway serves one pinned Runner. Registrations are volatile, so a restart
// requires the phone to reconnect. No ciphertext or plaintext is stored.
type Gateway struct {
	Runner  ed25519.PublicKey
	Deliver func(context.Context, string, []byte, string, string, int64) int
	mu      sync.Mutex
	devices map[string]*registration
	used    map[string]int64
	recent  []time.Time
}

func spend(history *[]time.Time, max int, now time.Time) bool {
	for len(*history) > 0 && now.Sub((*history)[0]) >= time.Minute {
		*history = (*history)[1:]
	}
	if len(*history) >= max {
		return false
	}
	*history = append(*history, now)
	return true
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var e envelope
	var m message
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8192))
	if err != nil || r.Method != "POST" || json.Unmarshal(body, &e) != nil {
		w.WriteHeader(400)
		return
	}
	blob, err := raw.DecodeString(e.Signed)
	now := time.Now()
	if err != nil || len(blob) <= 64 || len(g.Runner) != 32 || !ed25519.Verify(g.Runner, blob[64:], blob[:64]) ||
		json.Unmarshal(blob[64:], &m) != nil || m.At < now.Unix()-60 || m.At > now.Unix()+10 || r.URL.Path != "/"+m.Purpose ||
		m.Purpose == "send" && (m.Expires <= now.Unix() || m.Expires <= m.At || m.Expires > m.At+3600) {
		w.WriteHeader(403)
		return
	}
	g.mu.Lock()
	if g.used == nil {
		g.used = map[string]int64{}
		g.devices = map[string]*registration{}
	}
	for nonce, at := range g.used {
		if at < now.Unix()-60 {
			delete(g.used, nonce)
		}
	}
	if _, ok := g.used[m.Nonce]; ok || !spend(&g.recent, 120, now) {
		g.mu.Unlock()
		w.WriteHeader(429)
		return
	}
	g.used[m.Nonce] = m.At
	d := g.devices[m.Device]
	if m.Purpose == "register" {
		token, err := hex.DecodeString(e.Token)
		if err != nil || len(token) < 16 || len(token) > 256 || (d == nil && len(g.devices) >= 1024) {
			g.mu.Unlock()
			w.WriteHeader(400)
			return
		}
		if d == nil {
			d = &registration{}
			g.devices[m.Device] = d
		}
		if d.token != e.Token {
			var b [32]byte
			rand.Read(b[:])
			d.handle = raw.EncodeToString(b[:])
			d.token = e.Token
		}
		handle := d.handle
		g.mu.Unlock()
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]string{"handle": handle})
		return
	}
	if m.Purpose != "send" || d == nil || d.handle != m.Handle {
		g.mu.Unlock()
		w.WriteHeader(410)
		return
	}
	if !spend(&d.recent, 8, now) {
		g.mu.Unlock()
		w.WriteHeader(429)
		return
	}
	token := d.token
	g.mu.Unlock()
	// The phone verifies the Runner signature before opening the ciphertext.
	payload, _ := json.Marshal(map[string]any{"aps": map[string]any{"mutable-content": 1, "alert": map[string]string{"title": "Lazybox", "body": "Open Lazybox to see an update."}}, "signed": e.Signed})
	if len(payload) > 4096 || len(m.Collapse) > 64 || bytes.ContainsAny([]byte(m.Collapse), "\r\n") {
		w.WriteHeader(400)
		return
	}
	status := g.Deliver(r.Context(), token, payload, m.Collapse, m.Urgency, m.Expires)
	if status == 410 {
		g.mu.Lock()
		if current := g.devices[m.Device]; current != nil && current.handle == m.Handle {
			delete(g.devices, m.Device)
		}
		g.mu.Unlock()
	}
	w.WriteHeader(status)
}
