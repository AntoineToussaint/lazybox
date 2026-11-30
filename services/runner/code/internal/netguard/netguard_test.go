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
	} {
		if Public(net.ParseIP(address)) {
			t.Errorf("%q is not on the internet", address)
		}
	}
}
