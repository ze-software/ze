//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- firewall expression dependencies

package firewallnft

import (
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

// tableFamilyOptions maps each firewall table family to the kernel option that
// compiles its support into nf_tables, enrolled with its own pair of codes.
// Even an empty table needs its family's support, and there is no
// nf_tables_bridge module. The keys are the model's table families, so a
// family the model gains without its option here is a finding of
// `./le arch enumeration check`. Each entry is complete as written, its codes
// literals the doctor-coverage gate reads, and init only enrolls it, in key
// order.
//
// enumeration: yang ze-firewall-conf/firewall/table/family
var tableFamilyOptions = map[string]kernelcap.Capability{
	"ip": {
		Subsystem: "firewall-table-ip", Component: kernelcapComponent, InUse: firewallTableFamilyInUse("ip"),
		Kernel: "CONFIG_NF_TABLES_IPV4", ConfigLeaf: "firewall table family ip",
		CodeAbsent: "doctor-firewall-table-ip-unavailable", CodeUnknown: "doctor-firewall-table-ip-unknown",
	},
	"ip6": {
		Subsystem: "firewall-table-ip6", Component: kernelcapComponent, InUse: firewallTableFamilyInUse("ip6"),
		Kernel: "CONFIG_NF_TABLES_IPV6", ConfigLeaf: "firewall table family ip6",
		CodeAbsent: "doctor-firewall-table-ip6-unavailable", CodeUnknown: "doctor-firewall-table-ip6-unknown",
	},
	"inet": {
		Subsystem: "firewall-table-inet", Component: kernelcapComponent, InUse: firewallTableFamilyInUse("inet"),
		Kernel: "CONFIG_NF_TABLES_INET", ConfigLeaf: "firewall table family inet",
		CodeAbsent: "doctor-firewall-table-inet-unavailable", CodeUnknown: "doctor-firewall-table-inet-unknown",
	},
	"bridge": {
		Subsystem: "firewall-table-bridge", Component: kernelcapComponent, InUse: firewallTableFamilyInUse("bridge"),
		Kernel: "CONFIG_NF_TABLES_BRIDGE", ConfigLeaf: "firewall table family bridge",
		CodeAbsent: "doctor-firewall-table-bridge-unavailable", CodeUnknown: "doctor-firewall-table-bridge-unknown",
	},
	"arp": {
		Subsystem: "firewall-table-arp", Component: kernelcapComponent, InUse: firewallTableFamilyInUse("arp"),
		Kernel: "CONFIG_NF_TABLES_ARP", ConfigLeaf: "firewall table family arp",
		CodeAbsent: "doctor-firewall-table-arp-unavailable", CodeUnknown: "doctor-firewall-table-arp-unknown",
	},
	"netdev": {
		Subsystem: "firewall-table-netdev", Component: kernelcapComponent, InUse: firewallTableFamilyInUse("netdev"),
		Kernel: "CONFIG_NF_TABLES_NETDEV", ConfigLeaf: "firewall table family netdev",
		CodeAbsent: "doctor-firewall-table-netdev-unavailable", CodeUnknown: "doctor-firewall-table-netdev-unknown",
	},
}

// firewallTableFamilyInUse reports whether the configuration holds a table of family.
func firewallTableFamilyInUse(family string) func(*config.Tree) bool {
	return func(tree *config.Tree) bool {
		return firewallHasTable(tree, func(t *config.Tree) bool {
			configured, ok := t.Get("family")
			return ok && configured == family
		})
	}
}

func init() {
	const (
		natChain = "firewall table chain type nat"
		logLeaf  = "firewall table chain term then log"
		reject   = "firewall table chain term then reject"
		fib      = "firewall table chain term when destination-local or fib"
	)
	for _, tableFamily := range slices.Sorted(maps.Keys(tableFamilyOptions)) {
		kernelcap.MustRegisterOption(tableFamilyOptions[tableFamily])
	}
	kernelcap.MustRegisterOption(kernelcap.Capability{
		Subsystem: "firewall-conntrack-mark", Component: kernelcapComponent, Kernel: "CONFIG_NF_CONNTRACK_MARK",
		ConfigLeaf: "firewall connection-mark or connection-mark-set", InUse: firewallConnMarkInUse,
		CodeAbsent: "doctor-firewall-conntrack-mark-unavailable", CodeUnknown: "doctor-firewall-conntrack-mark-unknown",
	})

	logRule := firewallActionInUse("log")
	// An inet reject sends replies through both IP helpers, but has its own
	// nftables expression. The ip and ip6 expressions serve single-family tables.
	rejectIn := func(families ...string) func(*config.Tree) bool {
		return firewallExpressionIn(firewallAction("reject"), families...)
	}
	for _, module := range []kernelcap.Capability{ //nolint:gocritic // rangeValCopy: runs once at init; the literal stays in the range clause, where the enumeration gate reads it as the declaration of these doctor codes
		{
			Subsystem: "firewall-conntrack", Component: kernelcapComponent, Kernel: "CONFIG_NF_CONNTRACK", Modules: []string{"nf_conntrack"},
			ConfigLeaf: "firewall connection tracking, NAT or flowtable", InUse: firewallConntrackInUse,
			CodeAbsent: "doctor-firewall-conntrack-unavailable", CodeUnknown: "doctor-firewall-conntrack-unknown",
		},
		{
			Subsystem: "firewall-conntrack-bridge", Component: kernelcapComponent, Kernel: "CONFIG_NF_CONNTRACK_BRIDGE", Modules: []string{"nf_conntrack_bridge"},
			ConfigLeaf: "firewall table family bridge with connection tracking",
			InUse:      firewallExpressionIn(firewallTrackedTerm, "bridge"),
			CodeAbsent: "doctor-firewall-conntrack-bridge-unavailable", CodeUnknown: "doctor-firewall-conntrack-bridge-unknown",
		},
		{
			Subsystem: "firewall-ct", Component: kernelcapComponent, Kernel: "CONFIG_NFT_CT", Modules: []string{"nft_ct"},
			ConfigLeaf: "firewall connection-state, connection-mark, connection-mark-set or notrack", InUse: firewallCTInUse,
			CodeAbsent: "doctor-firewall-ct-unavailable", CodeUnknown: "doctor-firewall-ct-unknown",
		},
		// Linux builds the chain and the snat/dnat expression as separate modules
		// under CONFIG_NFT_NAT. An empty NAT chain needs only the former.
		{
			Subsystem: "firewall-nat", Component: kernelcapComponent, Kernel: "CONFIG_NF_NAT", Modules: []string{"nf_nat"},
			ConfigLeaf: natChain, InUse: firewallNATInUse,
			CodeAbsent: "doctor-firewall-nat-unavailable", CodeUnknown: "doctor-firewall-nat-unknown",
		},
		{
			Subsystem: "firewall-chain-nat", Component: kernelcapComponent, Kernel: "CONFIG_NFT_NAT", Modules: []string{"nft_chain_nat"},
			ConfigLeaf: natChain, InUse: firewallNATInUse,
			CodeAbsent: "doctor-firewall-chain-nat-unavailable", CodeUnknown: "doctor-firewall-chain-nat-unknown",
		},
		{
			Subsystem: "firewall-snat-dnat", Component: kernelcapComponent, Kernel: "CONFIG_NFT_NAT", Modules: []string{"nft_nat"},
			ConfigLeaf: "firewall table chain term then snat or dnat", InUse: firewallActionInUse("snat", "dnat"),
			CodeAbsent: "doctor-firewall-snat-dnat-unavailable", CodeUnknown: "doctor-firewall-snat-dnat-unknown",
		},
		{
			Subsystem: "firewall-masquerade", Component: kernelcapComponent, Kernel: "CONFIG_NFT_MASQ", Modules: []string{"nft_masq"},
			ConfigLeaf: "firewall table chain term then masquerade", InUse: firewallActionInUse("masquerade"),
			CodeAbsent: "doctor-firewall-masquerade-unavailable", CodeUnknown: "doctor-firewall-masquerade-unknown",
		},
		{
			Subsystem: "firewall-redirect", Component: kernelcapComponent, Kernel: "CONFIG_NFT_REDIR", Modules: []string{"nft_redir"},
			ConfigLeaf: "firewall table chain term then redirect", InUse: firewallActionInUse("redirect"),
			CodeAbsent: "doctor-firewall-redirect-unavailable", CodeUnknown: "doctor-firewall-redirect-unknown",
		},
		{
			Subsystem: "firewall-log", Component: kernelcapComponent, Kernel: "CONFIG_NFT_LOG", Modules: []string{"nft_log"},
			ConfigLeaf: logLeaf, InUse: logRule,
			CodeAbsent: "doctor-firewall-log-unavailable", CodeUnknown: "doctor-firewall-log-unknown",
		},
		{
			Subsystem: "firewall-log-syslog", Component: kernelcapComponent, Kernel: "CONFIG_NF_LOG_SYSLOG", Modules: []string{"nf_log_syslog"},
			ConfigLeaf: logLeaf, InUse: logRule,
			CodeAbsent: "doctor-firewall-log-syslog-unavailable", CodeUnknown: "doctor-firewall-log-syslog-unknown",
		},
		{
			Subsystem: "firewall-limit", Component: kernelcapComponent, Kernel: "CONFIG_NFT_LIMIT", Modules: []string{"nft_limit"},
			ConfigLeaf: "firewall table chain term then limit-rate", InUse: firewallActionInUse("limit-rate"),
			CodeAbsent: "doctor-firewall-limit-unavailable", CodeUnknown: "doctor-firewall-limit-unknown",
		},
		{
			Subsystem: "firewall-reject", Component: kernelcapComponent, Kernel: "CONFIG_NFT_REJECT", Modules: []string{"nft_reject"},
			ConfigLeaf: reject, InUse: firewallActionInUse("reject"),
			CodeAbsent: "doctor-firewall-reject-unavailable", CodeUnknown: "doctor-firewall-reject-unknown",
		},
		{
			Subsystem: "firewall-reject-ipv4", Component: kernelcapComponent, Kernel: "CONFIG_NFT_REJECT_IPV4", Modules: []string{"nft_reject_ipv4"},
			ConfigLeaf: reject, InUse: rejectIn("ip"),
			CodeAbsent: "doctor-firewall-reject-ipv4-unavailable", CodeUnknown: "doctor-firewall-reject-ipv4-unknown",
		},
		{
			Subsystem: "firewall-reject-ipv6", Component: kernelcapComponent, Kernel: "CONFIG_NFT_REJECT_IPV6", Modules: []string{"nft_reject_ipv6"},
			ConfigLeaf: reject, InUse: rejectIn("ip6"),
			CodeAbsent: "doctor-firewall-reject-ipv6-unavailable", CodeUnknown: "doctor-firewall-reject-ipv6-unknown",
		},
		{
			Subsystem: "firewall-reject-inet", Component: kernelcapComponent, Kernel: "CONFIG_NFT_REJECT_INET", Modules: []string{"nft_reject_inet"},
			ConfigLeaf: reject, InUse: rejectIn("inet"),
			CodeAbsent: "doctor-firewall-reject-inet-unavailable", CodeUnknown: "doctor-firewall-reject-inet-unknown",
		},
		{
			Subsystem: "firewall-reject-bridge", Component: kernelcapComponent, Kernel: "CONFIG_NFT_BRIDGE_REJECT", Modules: []string{"nft_reject_bridge"},
			ConfigLeaf: reject, InUse: rejectIn("bridge"),
			CodeAbsent: "doctor-firewall-reject-bridge-unavailable", CodeUnknown: "doctor-firewall-reject-bridge-unknown",
		},
		{
			Subsystem: "firewall-reject-netdev", Component: kernelcapComponent, Kernel: "CONFIG_NFT_REJECT_NETDEV", Modules: []string{"nft_reject_netdev"},
			ConfigLeaf: reject, InUse: rejectIn("netdev"),
			CodeAbsent: "doctor-firewall-reject-netdev-unavailable", CodeUnknown: "doctor-firewall-reject-netdev-unknown",
		},
		{
			Subsystem: "firewall-reject-reply-ipv4", Component: kernelcapComponent, Kernel: "CONFIG_NF_REJECT_IPV4", Modules: []string{"nf_reject_ipv4"},
			ConfigLeaf: reject, InUse: rejectIn("ip", "inet", "bridge", "netdev"),
			CodeAbsent: "doctor-firewall-reject-reply-ipv4-unavailable", CodeUnknown: "doctor-firewall-reject-reply-ipv4-unknown",
		},
		{
			Subsystem: "firewall-reject-reply-ipv6", Component: kernelcapComponent, Kernel: "CONFIG_NF_REJECT_IPV6", Modules: []string{"nf_reject_ipv6"},
			ConfigLeaf: reject, InUse: rejectIn("ip6", "inet", "bridge", "netdev"),
			CodeAbsent: "doctor-firewall-reject-reply-ipv6-unavailable", CodeUnknown: "doctor-firewall-reject-reply-ipv6-unknown",
		},
		// firewall-fib-inet already checks its two family-specific dependencies.
		{
			Subsystem: "firewall-fib", Component: kernelcapComponent, Kernel: "CONFIG_NFT_FIB", Modules: []string{"nft_fib"},
			ConfigLeaf: fib, InUse: firewallExpressionIn(firewallFIBTerm, "ip", "ip6", "inet"),
			CodeAbsent: "doctor-firewall-fib-unavailable", CodeUnknown: "doctor-firewall-fib-unknown",
		},
		{
			Subsystem: "firewall-fib-ipv4", Component: kernelcapComponent, Kernel: "CONFIG_NFT_FIB_IPV4", Modules: []string{nftFIBIPv4Module},
			ConfigLeaf: fib, InUse: firewallExpressionIn(firewallFIBTerm, "ip"),
			CodeAbsent: "doctor-firewall-fib-ipv4-unavailable", CodeUnknown: "doctor-firewall-fib-ipv4-unknown",
		},
		{
			Subsystem: "firewall-fib-ipv6", Component: kernelcapComponent, Kernel: "CONFIG_NFT_FIB_IPV6", Modules: []string{nftFIBIPv6Module},
			ConfigLeaf: fib, InUse: firewallExpressionIn(firewallFIBTerm, "ip6"),
			CodeAbsent: "doctor-firewall-fib-ipv6-unavailable", CodeUnknown: "doctor-firewall-fib-ipv6-unknown",
		},
	} {
		kernelcap.MustRegisterModule(module)
	}
}

func firewallExpressionIn(match func(*config.Tree) bool, families ...string) func(*config.Tree) bool {
	return func(tree *config.Tree) bool {
		return firewallHasTableTermMatching(tree, func(table *config.Tree) bool {
			family, ok := table.Get("family")
			return ok && slices.Contains(families, family)
		}, match)
	}
}

func firewallActionInUse(names ...string) func(*config.Tree) bool {
	match := firewallAction(names...)
	return func(tree *config.Tree) bool {
		return firewallHasTermMatching(tree, match)
	}
}

// A bare presence flag such as "log;" is a value in the parsed tree.
// A block such as "log { level 4; }" is a container.
func firewallAction(names ...string) func(*config.Tree) bool {
	return func(term *config.Tree) bool {
		then := term.GetContainer("then")
		if then == nil {
			return false
		}
		for _, name := range names {
			if _, ok := then.Get(name); ok {
				return true
			}
			if then.GetContainer(name) != nil {
				return true
			}
		}
		return false
	}
}

func firewallConntrackInUse(tree *config.Tree) bool {
	return firewallCTInUse(tree) || firewallNATInUse(tree) || firewallFlowtableInUse(tree)
}

func firewallCTInUse(tree *config.Tree) bool {
	return firewallHasTermMatching(tree, func(term *config.Tree) bool {
		return firewallTrackedTerm(term) || firewallAction("notrack")(term)
	})
}

func firewallTrackedTerm(term *config.Tree) bool {
	return firewallWhenLeaf(term, "connection-state") || firewallConnMarkTerm(term)
}

func firewallConnMarkInUse(tree *config.Tree) bool {
	return firewallHasTermMatching(tree, firewallConnMarkTerm)
}

func firewallConnMarkTerm(term *config.Tree) bool {
	return firewallWhenLeaf(term, "connection-mark") || firewallAction("connection-mark-set")(term)
}

func firewallWhenLeaf(term *config.Tree, name string) bool {
	when := term.GetContainer(containerWhen)
	if when == nil {
		return false
	}
	_, ok := when.Get(name)
	return ok
}

func firewallFIBTerm(term *config.Tree) bool {
	return firewallWhenLeaf(term, "destination-local") || term.GetContainerPath("when/fib") != nil
}

func firewallHasTable(tree *config.Tree, match func(*config.Tree) bool) bool {
	if !firewallNftablesInUse(tree) {
		return false
	}
	for _, table := range tree.GetContainer(kernelcapComponent).GetListOrdered("table") {
		if table.Value == nil {
			continue
		}
		if match(table.Value) {
			return true
		}
	}
	return false
}

func firewallNATInUse(tree *config.Tree) bool {
	hasChain := firewallHasTable(tree, func(table *config.Tree) bool {
		for _, chain := range table.GetListOrdered("chain") {
			if chain.Value == nil {
				continue
			}
			if kind, _ := chain.Value.Get("type"); kind == "nat" {
				return true
			}
		}
		return false
	})
	return hasChain || firewallActionInUse("snat", "dnat", "masquerade", "redirect")(tree)
}
