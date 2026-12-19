//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- firewall expression dependencies

package firewallnft

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

func init() {
	const (
		natChain = "firewall table chain type nat"
		logLeaf  = "firewall table chain term then log"
		reject   = "firewall table chain term then reject"
		fib      = "firewall table chain term when destination-local or fib"
	)
	// These table families are compiled into nf_tables. Even an empty table
	// needs its family's support, and there is no nf_tables_bridge module.
	for _, table := range []struct{ family, symbol string }{
		{"ip", "CONFIG_NF_TABLES_IPV4"},
		{"ip6", "CONFIG_NF_TABLES_IPV6"},
		{"inet", "CONFIG_NF_TABLES_INET"},
		{"bridge", "CONFIG_NF_TABLES_BRIDGE"},
		{"arp", "CONFIG_NF_TABLES_ARP"},
		{"netdev", "CONFIG_NF_TABLES_NETDEV"},
	} {
		kernelcap.MustRegisterOption("firewall-table-"+table.family, kernelcapComponent, table.symbol,
			"firewall table family "+table.family, func(tree *config.Tree) bool {
				return firewallHasTable(tree, func(t *config.Tree) bool {
					family, ok := t.Get("family")
					return ok && family == table.family
				})
			})
	}

	kernelcap.MustRegisterModule("firewall-conntrack", kernelcapComponent, "CONFIG_NF_CONNTRACK", "nf_conntrack",
		"firewall connection tracking, NAT or flowtable", firewallConntrackInUse)
	kernelcap.MustRegisterModule("firewall-conntrack-bridge", kernelcapComponent, "CONFIG_NF_CONNTRACK_BRIDGE", "nf_conntrack_bridge",
		"firewall table family bridge with connection tracking", firewallExpressionIn(firewallTrackedTerm, "bridge"))
	kernelcap.MustRegisterModule("firewall-ct", kernelcapComponent, "CONFIG_NFT_CT", "nft_ct",
		"firewall connection-state, connection-mark, connection-mark-set or notrack", firewallCTInUse)
	kernelcap.MustRegisterOption("firewall-conntrack-mark", kernelcapComponent, "CONFIG_NF_CONNTRACK_MARK",
		"firewall connection-mark or connection-mark-set", firewallConnMarkInUse)

	// Linux builds the chain and the snat/dnat expression as separate modules
	// under CONFIG_NFT_NAT. An empty NAT chain needs only the former.
	kernelcap.MustRegisterModule("firewall-nat", kernelcapComponent, "CONFIG_NF_NAT", "nf_nat",
		natChain, firewallNATInUse)
	kernelcap.MustRegisterModule("firewall-chain-nat", kernelcapComponent, "CONFIG_NFT_NAT", "nft_chain_nat",
		natChain, firewallNATInUse)
	kernelcap.MustRegisterModule("firewall-snat-dnat", kernelcapComponent, "CONFIG_NFT_NAT", "nft_nat",
		"firewall table chain term then snat or dnat", firewallActionInUse("snat", "dnat"))
	kernelcap.MustRegisterModule("firewall-masquerade", kernelcapComponent, "CONFIG_NFT_MASQ", "nft_masq",
		"firewall table chain term then masquerade", firewallActionInUse("masquerade"))
	kernelcap.MustRegisterModule("firewall-redirect", kernelcapComponent, "CONFIG_NFT_REDIR", "nft_redir",
		"firewall table chain term then redirect", firewallActionInUse("redirect"))

	logRule := firewallActionInUse("log")
	kernelcap.MustRegisterModule("firewall-log", kernelcapComponent, "CONFIG_NFT_LOG", "nft_log", logLeaf, logRule)
	kernelcap.MustRegisterModule("firewall-log-syslog", kernelcapComponent, "CONFIG_NF_LOG_SYSLOG", "nf_log_syslog", logLeaf, logRule)
	kernelcap.MustRegisterModule("firewall-limit", kernelcapComponent, "CONFIG_NFT_LIMIT", "nft_limit",
		"firewall table chain term then limit-rate", firewallActionInUse("limit-rate"))

	// An inet reject sends replies through both IP helpers, but has its own
	// nftables expression. The ip and ip6 expressions serve single-family tables.
	rejectIn := func(families ...string) func(*config.Tree) bool {
		return firewallExpressionIn(firewallAction("reject"), families...)
	}
	kernelcap.MustRegisterModule("firewall-reject", kernelcapComponent, "CONFIG_NFT_REJECT", "nft_reject",
		reject, firewallActionInUse("reject"))
	kernelcap.MustRegisterModule("firewall-reject-ipv4", kernelcapComponent, "CONFIG_NFT_REJECT_IPV4", "nft_reject_ipv4",
		reject, rejectIn("ip"))
	kernelcap.MustRegisterModule("firewall-reject-ipv6", kernelcapComponent, "CONFIG_NFT_REJECT_IPV6", "nft_reject_ipv6",
		reject, rejectIn("ip6"))
	kernelcap.MustRegisterModule("firewall-reject-inet", kernelcapComponent, "CONFIG_NFT_REJECT_INET", "nft_reject_inet",
		reject, rejectIn("inet"))
	kernelcap.MustRegisterModule("firewall-reject-bridge", kernelcapComponent, "CONFIG_NFT_BRIDGE_REJECT", "nft_reject_bridge",
		reject, rejectIn("bridge"))
	kernelcap.MustRegisterModule("firewall-reject-netdev", kernelcapComponent, "CONFIG_NFT_REJECT_NETDEV", "nft_reject_netdev",
		reject, rejectIn("netdev"))
	kernelcap.MustRegisterModule("firewall-reject-reply-ipv4", kernelcapComponent, "CONFIG_NF_REJECT_IPV4", "nf_reject_ipv4",
		reject, rejectIn("ip", "inet", "bridge", "netdev"))
	kernelcap.MustRegisterModule("firewall-reject-reply-ipv6", kernelcapComponent, "CONFIG_NF_REJECT_IPV6", "nf_reject_ipv6",
		reject, rejectIn("ip6", "inet", "bridge", "netdev"))

	// firewall-fib-inet already checks its two family-specific dependencies.
	kernelcap.MustRegisterModule("firewall-fib", kernelcapComponent, "CONFIG_NFT_FIB", "nft_fib",
		fib, firewallExpressionIn(firewallFIBTerm, "ip", "ip6", "inet"))
	kernelcap.MustRegisterModule("firewall-fib-ipv4", kernelcapComponent, "CONFIG_NFT_FIB_IPV4", "nft_fib_ipv4",
		fib, firewallExpressionIn(firewallFIBTerm, "ip"))
	kernelcap.MustRegisterModule("firewall-fib-ipv6", kernelcapComponent, "CONFIG_NFT_FIB_IPV6", "nft_fib_ipv6",
		fib, firewallExpressionIn(firewallFIBTerm, "ip6"))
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
