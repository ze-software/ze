//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: ../../firewall/conntrack_helpers.go -- kernel ct helper assignment tables

package system

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

func init() {
	const leaf = "system conntrack module"
	for _, helper := range conntrackHelpers {
		name := helper.Name
		switch name {
		case "netbios-ns", "sane":
			continue // No NAT companion.
		case "snmp":
			name = "snmp_basic"
		}
		listed := conntrackHelperInUse(helper.Name)
		kernelcap.MustRegisterModule("conntrack-nat-"+helper.Name, doctorComponentSystem,
			"CONFIG_NF_NAT_"+strings.ToUpper(name), "nf_nat_"+name, leaf+" "+helper.Name+" with NAT",
			func(tree *config.Tree) bool { return listed(tree) && helperNATInUse(tree) })
	}
	kernelcap.MustRegisterOption("conntrack-helper-inet", doctorComponentSystem, "CONFIG_NF_TABLES_INET", leaf, helperFamilyInUse(ConntrackHelperBothFamilies))
	kernelcap.MustRegisterOption("conntrack-helper-ip", doctorComponentSystem, "CONFIG_NF_TABLES_IPV4", leaf, helperFamilyInUse(ConntrackHelperIPv4Only))
	kernelcap.MustRegisterModule("conntrack-helper-tables", doctorComponentSystem, "CONFIG_NF_TABLES", "nf_tables", leaf, helperTablesInUse)
	kernelcap.MustRegisterModule("conntrack-helper-ct", doctorComponentSystem, "CONFIG_NFT_CT", "nft_ct", leaf, helperTablesInUse)
	kernelcap.MustRegisterModule("conntrack-helper-tracking", doctorComponentSystem, "CONFIG_NF_CONNTRACK", "nf_conntrack", leaf, helperTablesInUse)
}

// Reuse the expression predicates from each linked NAT producer. An empty
// NAT chain has no translation, and a generated container rule counts too.
func helperNATInUse(tree *config.Tree) bool {
	for _, c := range kernelcap.Capabilities() {
		if slices.Contains(c.Modules, "nft_nat") || slices.Contains(c.Modules, "nft_masq") || slices.Contains(c.Modules, "nft_redir") {
			if c.InUse(tree) {
				return true
			}
		}
	}
	return false
}

// Match the two tables built by firewall.ConntrackHelperTables.
func helperFamilyInUse(family ConntrackHelperFamily) func(*config.Tree) bool {
	return func(tree *config.Tree) bool {
		ct := tree.GetContainerPath("system/conntrack")
		if ct == nil {
			return false
		}
		for _, name := range ct.GetSlice("module") {
			if h, err := ConntrackHelperByName(name); err == nil && h.Family == family {
				return true
			}
		}
		return false
	}
}

func helperTablesInUse(tree *config.Tree) bool {
	ct := tree.GetContainerPath("system/conntrack")
	return ct != nil && len(ct.GetSlice("module")) > 0
}
