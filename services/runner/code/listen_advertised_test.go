package main

import (
	"net"
	"net/url"
	"strconv"
	"testing"
)

// The Runner is reached at the address its listener bound, not at a name a
// client may resolve to another address first (localhost → ::1 on macOS).
func TestAdvertisedIsTheAddressTheListenerBound(t *testing.T) {
	listener, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	bound := listener.Addr().(*net.TCPAddr)
	got, err := advertised("http://localhost:" + strconv.Itoa(bound.Port))
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	if ip := net.ParseIP(u.Hostname()); ip == nil || !ip.Equal(bound.IP) || u.Port() != strconv.Itoa(bound.Port) {
		t.Fatalf("advertised %s, the listener bound %s", got, bound)
	}
	// An address already given as one is kept as it is.
	for _, literal := range []string{"http://127.0.0.1:4321", "http://[::1]:4321"} {
		if same, err := advertised(literal); err != nil || same != literal {
			t.Fatalf("%s became %s (%v)", literal, same, err)
		}
	}
}
