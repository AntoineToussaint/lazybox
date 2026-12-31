//go:build hubinterop

package hub

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestHubProducerInterop(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Getenv("LAZYBOX_TEST_HUB_FIXTURE"))
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		in.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("Hub fixture: %v", err)
		}
	}()
	var bootstrap struct {
		URL, Token  string
		Certificate []byte
	}
	if err := json.NewDecoder(out).Decode(&bootstrap); err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(bootstrap.Certificate)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
	defer tr.CloseIdleConnections()
	dir := t.TempDir()
	open := func() *Runner {
		r, err := OpenRunner(dir, bootstrap.URL, "lnk-one", tr)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	pin, interval, err := open().Enroll(ctx, bootstrap.Token, "interop", "enrolled")
	if err != nil {
		t.Fatal(err)
	}
	if pin.ID == "" || interval <= 0 {
		t.Fatal("missing identity or heartbeat interval")
	}
	// Reopen from disk to exercise persisted signing and link identities.
	next, err := open().Heartbeat(ctx, "after-restart")
	if err != nil {
		t.Fatal(err)
	}
	if next <= 0 {
		t.Fatal("missing heartbeat interval")
	}
	if err := json.NewEncoder(in).Encode(pin.ID); err != nil {
		t.Fatal(err)
	}
}
