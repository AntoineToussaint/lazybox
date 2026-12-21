// Command push-gateway runs separately from the Runner. Only this process has
// an APNs provider certificate. Its listener requires its own TLS identity.
package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/nativepush"
)

func required(name string) string {
	v := os.Getenv(name)
	if v == "" {
		log.Fatal("missing ", name)
	}
	return v
}

func main() {
	key, err := base64.StdEncoding.DecodeString(required("PUSH_RUNNER_KEY"))
	if err != nil || len(key) != 32 {
		log.Fatal("invalid Runner verification key")
	}
	cert, err := tls.LoadX509KeyPair(required("APNS_CERT"), required("APNS_KEY"))
	if err != nil {
		log.Fatal("cannot load APNs identity")
	}
	origin := map[string]string{"development": "https://api.sandbox.push.apple.com", "production": "https://api.push.apple.com"}[required("APNS_ENVIRONMENT")]
	if origin == "" {
		log.Fatal("invalid APNs environment")
	}
	provider := apple{origin, required("APNS_TOPIC"), &http.Client{Transport: &http.Transport{ForceAttemptHTTP2: true, TLSClientConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}}, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	server := http.Server{Addr: required("PUSH_LISTEN"), Handler: &nativepush.Gateway{Runner: key, Deliver: provider.send}, ReadTimeout: 5 * time.Second, WriteTimeout: 12 * time.Second, IdleTimeout: 30 * time.Second}
	log.Fatal(server.ListenAndServeTLS(required("PUSH_TLS_CERT"), required("PUSH_TLS_KEY")))
}

type apple struct {
	origin, topic string
	client        *http.Client
}

func (a apple) send(ctx context.Context, token string, body []byte, collapse, urgency string, expires int64) int {
	req, err := http.NewRequestWithContext(ctx, "POST", a.origin+"/3/device/"+token, bytes.NewReader(body))
	if err != nil {
		return 502
	}
	req.Header.Set("apns-topic", a.topic)
	req.Header.Set("apns-push-type", "alert")
	req.Header.Set("apns-collapse-id", collapse)
	req.Header.Set("apns-priority", "5")
	if urgency == "high" {
		req.Header.Set("apns-priority", "10")
	}
	req.Header.Set("apns-expiration", strconv.FormatInt(expires, 10))
	resp, err := a.client.Do(req)
	if err != nil {
		return 502
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
		return 204
	case 410:
		return 410
	case 400:
		var result struct{ Reason string }
		if json.NewDecoder(resp.Body).Decode(&result) == nil && result.Reason == "BadDeviceToken" {
			return 410
		}
	}
	return 502
}
