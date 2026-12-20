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

// conntrackHelperLeaf is the configuration every enrolment here answers for.
const conntrackHelperLeaf = "system conntrack module"

func init() {
	for _, helper := range conntrackHelpers {
		switch helper.Name {
		case conntrackNetBIOSNS, conntrackSANE:
			continue // No NAT companion.
		}
		kernelcap.MustRegister(conntrackNATHelperCapability(helper.Name))
	}
	kernelcap.MustRegisterOption(kernelcap.Capability{
		Subsystem: "conntrack-helper-inet", Component: doctorComponentSystem, Kernel: "CONFIG_NF_TABLES_INET",
		ConfigLeaf: conntrackHelperLeaf, InUse: helperFamilyInUse(ConntrackHelperBothFamilies),
		CodeAbsent: "doctor-conntrack-helper-inet-unavailable", CodeUnknown: "doctor-conntrack-helper-inet-unknown",
	})
	kernelcap.MustRegisterOption(kernelcap.Capability{
		Subsystem: "conntrack-helper-ip", Component: doctorComponentSystem, Kernel: "CONFIG_NF_TABLES_IPV4",
		ConfigLeaf: conntrackHelperLeaf, InUse: helperFamilyInUse(ConntrackHelperIPv4Only),
		CodeAbsent: "doctor-conntrack-helper-ip-unavailable", CodeUnknown: "doctor-conntrack-helper-ip-unknown",
	})
	kernelcap.MustRegisterModule(kernelcap.Capability{
		Subsystem: "conntrack-helper-tables", Component: doctorComponentSystem, Kernel: "CONFIG_NF_TABLES",
		Modules: []string{"nf_tables"}, ConfigLeaf: conntrackHelperLeaf, InUse: helperTablesInUse,
		CodeAbsent: "doctor-conntrack-helper-tables-unavailable", CodeUnknown: "doctor-conntrack-helper-tables-unknown",
	})
	kernelcap.MustRegisterModule(kernelcap.Capability{
		Subsystem: "conntrack-helper-ct", Component: doctorComponentSystem, Kernel: "CONFIG_NFT_CT",
		Modules: []string{"nft_ct"}, ConfigLeaf: conntrackHelperLeaf, InUse: helperTablesInUse,
		CodeAbsent: "doctor-conntrack-helper-ct-unavailable", CodeUnknown: "doctor-conntrack-helper-ct-unknown",
	})
	kernelcap.MustRegisterModule(kernelcap.Capability{
		Subsystem: "conntrack-helper-tracking", Component: doctorComponentSystem, Kernel: "CONFIG_NF_CONNTRACK",
		Modules: []string{"nf_conntrack"}, ConfigLeaf: conntrackHelperLeaf, InUse: helperTablesInUse,
		CodeAbsent: "doctor-conntrack-helper-tracking-unavailable", CodeUnknown: "doctor-conntrack-helper-tracking-unknown",
	})
}

// conntrackNATHelperCapability builds the enrolment of the NAT companion of the
// helper named helperName, in use when the helper is listed and a NAT producer
// translates. init registers it through kernelcap.MustRegister, not
// MustRegisterModule: every companion shares one code pair, which
// register_doctor_codes.go explains once, and MustRegisterModule would
// register that explanation again for each helper. So the probe, the module
// source and the order are set here, as conntrackHelperCapability sets them.
func conntrackNATHelperCapability(helperName string) kernelcap.Capability {
	name := helperName
	if name == conntrackSNMP {
		name = "snmp_basic" // The kernel's NAT companion of snmp.
	}
	module := "nf_nat_" + name
	kernelSym := "CONFIG_NF_NAT_" + strings.ToUpper(name)
	listed := conntrackHelperInUse(helperName)
	return kernelcap.Capability{
		Subsystem:    "conntrack-nat-" + helperName,
		Component:    doctorComponentSystem,
		Kernel:       kernelSym,
		ConfigLeaf:   conntrackHelperLeaf + " " + helperName + " with NAT",
		ModuleSource: kernelcap.SourceModules,
		Modules:      []string{module},
		CodeAbsent:   codeDoctorConntrackNATHelperUnavailable,
		CodeUnknown:  codeDoctorConntrackNATHelperUnknown,
		Order:        780,
		InUse:        func(tree *config.Tree) bool { return listed(tree) && helperNATInUse(tree) },
		Probe: func() kernelcap.Result {
			return kernelcap.ProbeModules(kernelcap.ModuleProbeSpec{Module: module, Config: kernelSym})
		},
	}
}

// Reuse the expression predicates from each linked NAT producer. An empty
// NAT chain has no translation, and a generated container rule counts too.
func helperNATInUse(tree *config.Tree) bool {
	capabilities := kernelcap.Capabilities()
	for i := range capabilities {
		if !natProducer(capabilities[i].Modules) {
			continue
		}
		if capabilities[i].InUse(tree) {
			return true
		}
	}
	return false
}

// natProducer reports whether modules name an nftables translation module.
func natProducer(modules []string) bool {
	return slices.Contains(modules, "nft_nat") || slices.Contains(modules, "nft_masq") || slices.Contains(modules, "nft_redir")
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
