package netguard

import (
	"net"
	"testing"
)

func TestPublic(t *testing.T) {
	for _, address := range []string{"93.184.215.14", "1.1.1.1", "::ffff:1.1.1.1", "2606:4700:4700::1111"} {
		if !Public(net.ParseIP(address)) {
			t.Errorf("%s is on the internet", address)
		}
	}
	for _, address := range []string{
		"", "127.0.0.1", "0.0.0.0", "0.1.2.3", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.100.100.100",
		"198.18.0.1", "224.0.0.1", "240.0.0.1", "255.255.255.255",
		"::", "::1", "::127.0.0.1", "::ffff:127.0.0.1", "::ffff:10.0.0.1", "fd00::1", "fe80::1", "fec0::1", "ff02::1",
		"64:ff9b::7f00:1", "64:ff9b:1::a00:1", "2002:7f00:1::",
		"168.63.129.16", "192.0.0.192", "192.0.2.1", "192.88.99.1", "198.51.100.1", "203.0.113.1", "::ffff:192.0.0.192",
		"2001::1", "2001:0:7f00:1::", "2001:20::1", "2001:db8::1", "3fff::1", "100::1", "5f00::1", "::ffff:0:7f00:1",
	} {
		if Public(net.ParseIP(address)) {
			t.Errorf("%q is not on the internet", address)
		}
	}
}

// A machine's own address can be a public one: a global IPv6 address, or a
// server's IPv4.
func TestThisMachinesPublicAddressesAndNetworksAreNotPublic(t *testing.T) {
	own := []net.Addr{
		&net.IPNet{IP: net.ParseIP("2600:1f18::5"), Mask: net.CIDRMask(64, 128)},
		&net.IPNet{IP: net.ParseIP("93.184.215.14"), Mask: net.CIDRMask(32, 32)},
	}
	for address, want := range map[string]bool{
		"2600:1f18::5": false, "2600:1f18::6": false, "2600:1f18:0:1::6": true,
		"93.184.215.14": false, "::ffff:93.184.215.14": false, "93.184.215.15": true,
	} {
		if got := public(net.ParseIP(address), own); got != want {
			t.Errorf("%s: got %v, want %v", address, got, want)
		}
	}
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range addresses {
		if n, ok := address.(*net.IPNet); ok && Public(n.IP) {
			t.Errorf("this machine's %s is public", n.IP)
		}
	}
}
