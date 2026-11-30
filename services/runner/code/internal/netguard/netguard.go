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
	// The rest of IANA's special-purpose registries: protocol assignments
	// (192.0.0.192 is a cloud's metadata service; 2001::/23 includes Teredo,
	// which embeds an IPv4 address), documentation and 6to4 relays.
	mustCIDR("192.0.0.0/24"),
	// Azure's platform endpoint, a public address only its own VMs reach.
	mustCIDR("168.63.129.16/32"),
	mustCIDR("192.0.2.0/24"),
	mustCIDR("192.88.99.0/24"),
	mustCIDR("198.51.100.0/24"),
	mustCIDR("203.0.113.0/24"),
	mustCIDR("2001::/23"),
	mustCIDR("2001:db8::/32"),
	mustCIDR("3fff::/20"),
}

// globalIPv6 is all the IPv6 space IANA allocates to the internet.
var globalIPv6 = mustCIDR("2000::/3")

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
	if ip.To4() == nil && !globalIPv6.Contains(ip) {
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
