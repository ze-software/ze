//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- firewall expression dependencies

package firewallnft

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// VALIDATES: the registered checks demand exactly the modules used by a rule.
// PREVENTS: one expression requiring another family's modules or affecting VPP.
func TestFirewallExpressionCapabilities(t *testing.T) {
	for _, tc := range []struct {
		family, block, key, value string
		want                      []string
	}{
		{"ip", "when", "protocol", "tcp", nil},
		{"bridge", "when", "connection-state", "established", []string{"nf_conntrack", "nf_conntrack_bridge", "nft_ct"}},
		{"bridge", "then", "notrack", "true", []string{"nf_conntrack", "nft_ct"}},
		{"bridge", "then", "reject", "true", []string{"nf_reject_ipv4", "nf_reject_ipv6", "nft_reject", "nft_reject_bridge"}},
		{"netdev", "then", "reject", "true", []string{"nf_reject_ipv4", "nf_reject_ipv6", "nft_reject", "nft_reject_netdev"}},
		{"inet", "when", "connection-state", "new", []string{"nf_conntrack", "nft_ct"}},
		{"ip", "when", "connection-mark", "1", []string{"CONFIG_NF_CONNTRACK_MARK", "nf_conntrack", "nft_ct"}},
		{"ip6", "then", "connection-mark-set", "", []string{"CONFIG_NF_CONNTRACK_MARK", "nf_conntrack", "nft_ct"}},
		{"ip", "then", "mark-set", "", nil},
		{"ip", "then", "notrack", "true", []string{"nf_conntrack", "nft_ct"}},
		{"inet", "then", "log", "true", []string{"nf_log_syslog", "nft_log"}},
		{"ip", "then", "log", "", []string{"nf_log_syslog", "nft_log"}},
		{"inet", "then", "limit-rate", "", []string{"nft_limit"}},
		{"ip", "then", "reject", "true", []string{"nf_reject_ipv4", "nft_reject", "nft_reject_ipv4"}},
		{"ip6", "then", "reject", "", []string{"nf_reject_ipv6", "nft_reject", "nft_reject_ipv6"}},
		{"inet", "then", "reject", "true", []string{"nf_reject_ipv4", "nf_reject_ipv6", "nft_reject", "nft_reject_inet"}},
		{"ip", "when", "destination-local", "true", []string{"nft_fib", "nft_fib_ipv4"}},
		{"ip6", "when", "fib", "", []string{"nft_fib", "nft_fib_ipv6"}},
		{"inet", "when", "fib", "", []string{"nft_fib", "nft_fib_inet", "nft_fib_ipv4", "nft_fib_ipv6"}},
	} {
		t.Run(tc.family+"/"+tc.key, func(t *testing.T) {
			setup := func(term *config.Tree) {
				block := term.GetOrCreateContainer(tc.block)
				if tc.value == "" {
					block.GetOrCreateContainer(tc.key)
					return
				}
				block.Set(tc.key, tc.value)
			}
			want := append([]string{firewallFamilyRequirements[tc.family]}, tc.want...)
			slices.Sort(want)
			checkFirewallRequirements(t, makeFirewallFamilyTermTree("", tc.family, setup), want)
			checkFirewallRequirements(t, makeFirewallFamilyTermTree("vpp", tc.family, setup), nil)
		})
	}
}

// VALIDATES: a NAT base chain needs its own module even with no terms.
// PREVENTS: loading every translation expression for an empty or masquerade-only chain.
func TestFirewallNATCapabilities(t *testing.T) {
	for _, tc := range []struct {
		action, module string
	}{
		{"", ""},
		{"snat", "nft_nat"},
		{"dnat", "nft_nat"},
		{"masquerade", "nft_masq"},
		{"redirect", "nft_redir"},
	} {
		t.Run(tc.action, func(t *testing.T) {
			tree := config.NewTree()
			fw := tree.GetOrCreateContainer("firewall")
			fw.Set("backend", "kernel")
			table := config.NewTree()
			table.Set("family", "ip")
			fw.AddListEntry("table", "nat", table)
			chain := config.NewTree()
			chain.Set("type", "nat")
			table.AddListEntry("chain", "translate", chain)
			want := []string{"CONFIG_NF_TABLES_IPV4", "nf_conntrack", "nf_nat", "nft_chain_nat"}
			if tc.action != "" {
				term := config.NewTree()
				then := term.GetOrCreateContainer("then")
				if tc.action == "masquerade" {
					then.Set(tc.action, "true")
				} else {
					then.GetOrCreateContainer(tc.action)
				}
				chain.AddListEntry("term", "translate", term)
				want = append(want, tc.module)
			}
			checkFirewallRequirements(t, tree, want)
			fw.Set("backend", "vpp")
			checkFirewallRequirements(t, tree, nil)
		})
	}
}

func checkFirewallRequirements(t *testing.T, tree *config.Tree, want []string) {
	t.Helper()
	var got []string
	capabilities := kernelcap.Capabilities()
	for i := range capabilities {
		entry := &capabilities[i]
		if entry.Component != kernelcapComponent {
			continue
		}
		if entry.Subsystem == subsystemFirewallNftables {
			continue
		}
		if !entry.InUse(tree) {
			continue
		}
		for _, code := range []string{entry.CodeAbsent, entry.CodeUnknown} {
			if diagnostic.Lookup(code) == nil {
				t.Errorf("%s has unregistered diagnostic %q", entry.Subsystem, code)
			}
		}
		if entry.ModuleSource == kernelcap.SourceBuiltIn {
			got = append(got, entry.Kernel)
		} else {
			got = append(got, entry.Modules...)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("firewall requirements = %v, want %v", got, want)
	}
}

var firewallFamilyRequirements = map[string]string{
	"inet":   "CONFIG_NF_TABLES_INET",
	"ip":     "CONFIG_NF_TABLES_IPV4",
	"ip6":    "CONFIG_NF_TABLES_IPV6",
	"arp":    "CONFIG_NF_TABLES_ARP",
	"bridge": "CONFIG_NF_TABLES_BRIDGE",
	"netdev": "CONFIG_NF_TABLES_NETDEV",
}

// VALIDATES: a table needs its family even with no chains or terms.
// PREVENTS: checking all address families whenever any firewall table exists.
func TestFirewallTableFamilyCapabilities(t *testing.T) {
	for family, symbol := range firewallFamilyRequirements {
		t.Run(family, func(t *testing.T) {
			tree := config.NewTree()
			fw := tree.GetOrCreateContainer("firewall")
			table := config.NewTree()
			table.Set("family", family)
			fw.AddListEntry("table", "empty", table)
			checkFirewallRequirements(t, tree, []string{symbol})
			fw.Set("backend", "vpp")
			checkFirewallRequirements(t, tree, nil)
		})
	}
}
