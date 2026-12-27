//go:build linux

// Design: docs/architecture/core-design.md -- Linux sysctl known-keys
// Overview: known.go -- registry types and functions

package sysctl

import "github.com/ze-software/ze/internal/core/opererr"

const (
	keyIPv4AllForwarding        = "net.ipv4.conf.all.forwarding"
	keyIPv4AllAcceptRedirects   = "net.ipv4.conf.all.accept_redirects"
	keyIPv6IfaceForceForwarding = "net.ipv6.conf.<iface>.force_forwarding"
	keyIPv6AllForceForwarding   = "net.ipv6.conf.all.force_forwarding"
	keyIPv6GCMinIntervalMS      = "net.ipv6.route.gc_min_interval_ms"
)

func init() {
	// System-wide keys. ip_forward is the same kernel value as conf.all.forwarding
	// (net/ipv4/devinet.c ctl_forward_entry, devinet_init_net). Linux
	// takes any integer for it (proc_dointvec), and a config can hold ip_forward 2.
	MustRegister(KeyDef{
		Name: "net.ipv4.ip_forward", Type: TypeInt,
		Description: "Enable IPv4 forwarding globally, another name of net.ipv4.conf.all.forwarding", Platform: PlatformLinux,
		SameAs: keyIPv4AllForwarding,
	})
	MustRegister(KeyDef{
		Name: keyIPv4AllForwarding, Type: TypeBool,
		Description: "Enable IPv4 forwarding globally", Platform: PlatformLinux,
		// net/ipv4/devinet.c inet_forward_change writes the new value into
		// every device's forwarding and into default.forwarding. Linux
		// forwards IPv4 only on a device whose own forwarding is 1
		// (ip_route_input_slow reads IN_DEV_FORWARD), so a unit with ipv4
		// forwarding false is re-applied after the copy.
		Propagates: []string{keyIPv4IfaceForwarding},
		// The same function sets it to the opposite of the forwarding value.
		Inverts: []string{keyIPv4AllAcceptRedirects},
	})
	MustRegister(KeyDef{
		Name: "net.ipv6.conf.all.forwarding", Type: TypeBool,
		Description: "Enable IPv6 forwarding globally", Platform: PlatformLinux,
		// net/ipv6/addrconf.c addrconf_forward_change writes the new value
		// into every device's forwarding and into default.forwarding, and
		// zeroes every device's force_forwarding when the value is 0, but
		// leaves all.force_forwarding as it is. The
		// copy stands on a device nothing in Ze manages: with all.forwarding
		// 1 the kernel forwards IPv6 arriving there (ip6_forward), so the
		// device is a router. A device whose forwarding a unit or a config
		// value sets is re-applied.
		Propagates: []string{keyIPv6IfaceForwarding},
		AlsoWrites: []string{keyIPv6IfaceForceForwarding},
		ZeroClears: keyIPv6AllForceForwarding,
	})
	// The other `all` keys that Linux copies into every device
	// (net/ipv6/addrconf.c addrconf_disable_change, addrconf_linkdown_change,
	// addrconf_sysctl_addr_gen_mode and addrconf_force_forward_change). The type of each
	// is what Linux takes: any integer for the first two (proc_dointvec), 0 to 3 for
	// addr_gen_mode (check_addr_gen_mode), and 0 or 1 for force_forwarding, whose handler
	// reads an integer between SYSCTL_ZERO and SYSCTL_ONE.
	MustRegister(KeyDef{
		Name: "net.ipv6.conf.all.disable_ipv6", Type: TypeInt,
		Description: "Disable IPv6 on every interface", Platform: PlatformLinux,
		Propagates: []string{"net.ipv6.conf.<iface>.disable_ipv6"},
	})
	MustRegister(KeyDef{
		Name: "net.ipv6.conf.all.ignore_routes_with_linkdown", Type: TypeInt,
		Description: "Ignore IPv6 routes whose link is down, on every interface", Platform: PlatformLinux,
		Propagates: []string{"net.ipv6.conf.<iface>.ignore_routes_with_linkdown"},
	})
	MustRegister(KeyDef{
		Name: "net.ipv6.conf.all.addr_gen_mode", Type: TypeIntRange, Min: 0, Max: 3,
		Description: "How IPv6 link-local and autoconf addresses are made (0=EUI-64, 1=none, 2=stable secret, 3=random secret)", Platform: PlatformLinux,
		Propagates: []string{"net.ipv6.conf.<iface>.addr_gen_mode"},
	})
	MustRegister(KeyDef{
		Name: keyIPv6AllForceForwarding, Type: TypeIntRange, Min: 0, Max: 1,
		Description: "Enable IPv6 forwarding on every interface whatever the global switch says", Platform: PlatformLinux,
		Propagates: []string{keyIPv6IfaceForceForwarding},
	})
	MustRegister(KeyDef{
		Name: "net.ipv4.conf.all.rp_filter", Type: TypeIntRange, Min: 0, Max: 2,
		Description: "Reverse path filter mode (0=off, 1=strict, 2=loose)", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: "net.ipv4.tcp_syncookies", Type: TypeBool,
		Description: "Enable TCP SYN cookies", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: "net.core.somaxconn", Type: TypeInt,
		Description: "Maximum listen backlog queue length", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: "net.core.rmem_max", Type: TypeIntRange, Min: 1, Max: 2147483647,
		Description: "Maximum OS receive buffer size for any socket in bytes", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: "net.ipv4.conf.all.log_martians", Type: TypeBool,
		Description: "Log packets with impossible source addresses", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: "kernel.numa_balancing", Type: TypeIntRange, Min: 0, Max: 1,
		Description: "Automatic NUMA memory balancing (0=disabled, 1=enabled)", Platform: PlatformLinux,
	})

	// Per-interface templates.
	MustRegister(KeyDef{
		Name: keyIPv4IfaceForwarding, Type: TypeBool, Template: true,
		Description: "Enable IPv4 forwarding on interface", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: keyIPv4ARPFilter, Type: TypeBool, Template: true,
		Description: "Enable ARP filter on interface", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: "net.ipv4.conf.<iface>.arp_accept", Type: TypeBool, Template: true,
		Description: "Accept gratuitous ARP on interface", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: "net.ipv4.conf.<iface>.proxy_arp", Type: TypeBool, Template: true,
		Description: "Enable proxy ARP on interface", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: "net.ipv4.conf.<iface>.arp_announce", Type: TypeIntRange, Min: 0, Max: 2, Template: true,
		Description: "ARP announce mode (0=any, 1=restrict, 2=best)", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: "net.ipv4.conf.<iface>.arp_ignore", Type: TypeIntRange, Min: 0, Max: 2, Template: true,
		Description: "ARP ignore mode (0=any, 1=local, 2=scope)", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: "net.ipv4.conf.<iface>.rp_filter", Type: TypeIntRange, Min: 0, Max: 2, Template: true,
		Description: "Per-interface reverse path filter", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: "net.ipv4.conf.<iface>.log_martians", Type: TypeBool, Template: true,
		Description: "Log packets with impossible source addresses", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: "net.ipv6.conf.<iface>.autoconf", Type: TypeBool, Template: true,
		Description: "Enable IPv6 SLAAC on interface", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: "net.ipv6.conf.<iface>.accept_ra", Type: TypeIntRange, Min: 0, Max: 2, Template: true,
		Description: "Accept Router Advertisements (0=off, 1=if-forwarding-off, 2=always)", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: keyIPv6IfaceForwarding, Type: TypeBool, Template: true,
		Description: "Enable IPv6 forwarding on interface", Platform: PlatformLinux,
	})

	registerNeighborNames("net.ipv4.neigh.<iface>.")
	registerNeighborNames("net.ipv6.neigh.<iface>.")

	// Path MTU aging. A PMTU learned from an ICMP Fragmentation Needed or Packet
	// Too Big expires after this many seconds and the route's MTU returns to the
	// device MTU (__ip_rt_update_pmtu in net/ipv4/route.c, rt6_do_update_pmtu in
	// net/ipv6/route.c). Each value is per network namespace. The PMTU of an
	// IPsec tunnel-mode SA lives on its outer route, so these keys are the period
	// RFC 4301 Section 8.2.2 asks to be configurable: "The period SHOULD be
	// configurable." The kernel converts seconds to jiffies (proc_dointvec_jiffies)
	// and refuses a value over INT_MAX/HZ, so the maximum holds for any HZ up to
	// 1000. The minimum is 1 because RFC 4301 Section 8.2.2 requires that "A given
	// PMTU has to remain in place long enough for a packet to get from the source
	// of the SA to the peer, and to propagate an ICMP error message if the current
	// PMTU is too big.", and 0 or less expires a PMTU the moment it is learned.
	MustRegister(KeyDef{
		Name: "net.ipv4.route.mtu_expires", Type: TypeIntRange, Min: 1, Max: 2147483,
		Description: "Seconds a learned IPv4 path MTU is kept before it returns to the link MTU", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: "net.ipv6.route.mtu_expires", Type: TypeIntRange, Min: 1, Max: 2147483,
		Description: "Seconds a learned IPv6 path MTU is kept before it returns to the link MTU", Platform: PlatformLinux,
	})

	// One kernel value under two names (net/ipv6/route.c ipv6_route_table_template). It starts
	// at half a second, which the name in seconds reads as 0.
	MustRegister(KeyDef{
		Name: keyIPv6GCMinIntervalMS, Type: TypeInt,
		Description: "Shortest time between two cleanups of the IPv6 route cache, in milliseconds", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: "net.ipv6.route.gc_min_interval", Type: TypeInt,
		Description: "Shortest time between two cleanups of the IPv6 route cache, in seconds", Platform: PlatformLinux,
		SameAs: keyIPv6GCMinIntervalMS, OtherUnit: true,
	})

	// MPLS sysctl keys (RFC 3031, RFC 3032).
	MustRegister(KeyDef{
		Name: "net.mpls.platform_labels", Type: TypeIntRange, Min: 0, Max: 1048575,
		Description: "Maximum MPLS label value supported by the platform", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: "net.mpls.ip_ttl_propagate", Type: TypeBool,
		Description: "Propagate IP TTL into MPLS header", Platform: PlatformLinux,
		// RFC 3032 Section 2.4.3
		Constraint: refuseMPLSTTLNoPropagate,
	})
	MustRegister(KeyDef{
		Name: "net.mpls.default_ttl", Type: TypeIntRange, Min: 1, Max: 255,
		Description: "Default TTL for MPLS-encapsulated packets", Platform: PlatformLinux,
	})
	MustRegister(KeyDef{
		Name: "net.mpls.conf.<iface>.input", Type: TypeBool, Template: true,
		Description: "Enable MPLS input on interface", Platform: PlatformLinux,
	})
}

// registerNeighborNames registers the three values of a neighbor table that Linux gives two
// names each (the REUSED entries of neigh_vars, under net/core). prefix is a template that
// also stands for `default`. The name with the finer unit is the canonical one, so a value
// from before Ze is given back without rounding.
func registerNeighborNames(prefix string) {
	for _, names := range []struct{ coarse, coarseUnit, fine, fineUnit, description string }{
		{"retrans_time", "in 1/100 of a second", "retrans_time_ms", "in milliseconds", "Time between two neighbor solicitations"},
		{"base_reachable_time", "in seconds", "base_reachable_time_ms", "in milliseconds", "Base of the time a neighbor stays reachable"},
		{"unres_qlen", "in packets", "unres_qlen_bytes", "in bytes", "Queue for a neighbor that is not resolved yet"},
	} {
		MustRegister(KeyDef{
			Name: prefix + names.fine, Type: TypeInt, Template: true,
			Description: names.description + ", " + names.fineUnit, Platform: PlatformLinux,
		})
		MustRegister(KeyDef{
			Name: prefix + names.coarse, Type: TypeInt, Template: true,
			Description: names.description + ", " + names.coarseUnit, Platform: PlatformLinux,
			SameAs: prefix + names.fine, OtherUnit: true,
		})
	}
}

// refuseMPLSTTLNoPropagate refuses turning off net.mpls.ip_ttl_propagate.
// fib-kernel pushes labels with an MPLS lwtunnel that carries label values and
// no MPLS_IPTUNNEL_TTL (buildMPLSEncap, internal/plugins/fib/kernel), so Linux
// mpls_xmit (net/mpls/mpls_iptunnel.c) copies the IP TTL into the label it
// imposes only while this key is 1, and imposes net.mpls.default_ttl when it
// is 0. The kernel's own default is 1 and Ze never writes 0, so this refuses
// only an operator's setting. Safe for concurrent use: it reads its argument
// only.
//
// RFC 3032 Section 2.4.3: "When an IP packet is first labeled, the TTL field of the label stack entry MUST BE set to the value of the IP TTL field."
func refuseMPLSTTLNoPropagate(value string) error {
	if value != "0" {
		return nil
	}
	return opererr.New(
		"sysctl net.mpls.ip_ttl_propagate 0 is refused",
		"RFC 3032 Section 2.4.3 requires a label pushed onto an IP packet to carry the packet's IP TTL, and with 0 Linux writes net.mpls.default_ttl into every label Ze pushes instead",
		"remove the net.mpls.ip_ttl_propagate sysctl setting, or set its value to 1",
	)
}
