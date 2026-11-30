// Package netguard tells the internet from this machine and its networks, for
// requests the Runner makes to an address someone else chose.
package netguard

import "net"

// refused are the ranges the net.IP predicates miss: the tailnet (CGNAT),
// "this network", benchmarking, broadcast and reserved, deprecated site-local
// IPv6, and the IPv6 prefixes that embed an IPv4 address (IPv4-compatible,
// NAT64, 6to4), through which a name could still reach a private or loopback
// host.
var refused = []*net.IPNet{
	mustCIDR("100.64.0.0/10"),
	mustCIDR("0.0.0.0/8"),
	mustCIDR("198.18.0.0/15"),
	mustCIDR("240.0.0.0/4"),
	mustCIDR("fec0::/10"),
	mustCIDR("::/96"),
	mustCIDR("64:ff9b::/96"),
	mustCIDR("64:ff9b:1::/48"),
	mustCIDR("2002::/16"),
}

func mustCIDR(cidr string) *net.IPNet {
	_, n, err := net.ParseCIDR(cidr)
	if err != nil {
		panic(err)
	}
	return n
}

// Public reports whether ip is an address on the internet: never this
// machine (its globally routable addresses included), a network it is on or
// the tailnet. Check the address a connection is made to
// (net.Dialer.Control), not a name looked up before it. The machine's
// addresses are read every time, because they change; when they cannot be
// read, nothing is public.
func Public(ip net.IP) bool {
	own, err := net.InterfaceAddrs()
	return err == nil && public(ip, own)
}

func public(ip net.IP, own []net.Addr) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	for _, n := range refused {
		if n.Contains(ip) {
			return false
		}
	}
	for _, address := range own {
		if n, ok := address.(*net.IPNet); ok && (n.IP.Equal(ip) || n.Contains(ip)) {
			return false
		}
	}
	return true
}
