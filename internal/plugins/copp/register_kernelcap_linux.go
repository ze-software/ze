//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: translate.go -- control-plane protection uses connection states even without a rate limit

package copp

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

func init() {
	const (
		component = "copp"
		leaf      = "control-plane-protection bgp"
	)
	kernelcap.MustRegisterOption(kernelcap.Capability{
		Subsystem: "copp-inet", Component: component, Kernel: "CONFIG_NF_TABLES_INET",
		ConfigLeaf: leaf, InUse: coppTablesInUse,
		CodeAbsent: "doctor-copp-inet-unavailable", CodeUnknown: "doctor-copp-inet-unknown",
	})
	modules := []kernelcap.Capability{
		{
			Subsystem: "copp-tables", Kernel: "CONFIG_NF_TABLES", Modules: []string{"nf_tables"},
			ConfigLeaf: leaf, InUse: coppTablesInUse,
			CodeAbsent: "doctor-copp-tables-unavailable", CodeUnknown: "doctor-copp-tables-unknown",
		},
		{
			Subsystem: "copp-tracking", Kernel: "CONFIG_NF_CONNTRACK", Modules: []string{"nf_conntrack"},
			ConfigLeaf: leaf, InUse: coppTablesInUse,
			CodeAbsent: "doctor-copp-tracking-unavailable", CodeUnknown: "doctor-copp-tracking-unknown",
		},
		{
			Subsystem: "copp-ct", Kernel: "CONFIG_NFT_CT", Modules: []string{"nft_ct"},
			ConfigLeaf: leaf, InUse: coppTablesInUse,
			CodeAbsent: "doctor-copp-ct-unavailable", CodeUnknown: "doctor-copp-ct-unknown",
		},
		{
			Subsystem: "copp-limit", Kernel: "CONFIG_NFT_LIMIT", Modules: []string{"nft_limit"},
			ConfigLeaf: leaf + " rate", InUse: coppRateInUse,
			CodeAbsent: "doctor-copp-limit-unavailable", CodeUnknown: "doctor-copp-limit-unknown",
		},
	}
	for i := range modules {
		modules[i].Component = component
		kernelcap.MustRegisterModule(modules[i])
	}
}

func coppTablesInUse(tree *config.Tree) bool {
	if tree == nil {
		return false
	}
	if fw := tree.GetContainer("firewall"); fw != nil {
		if backend, ok := fw.Get("backend"); ok && backend != "kernel" {
			return false
		}
	}
	cpp := tree.GetContainer(configRoot)
	if cpp == nil {
		return false
	}
	if cpp.IsInactive() {
		return false
	}
	bgp := cpp.GetContainer("bgp")
	return bgp != nil && !bgp.IsInactive()
}

func coppRateInUse(tree *config.Tree) bool {
	if !coppTablesInUse(tree) {
		return false
	}
	_, limited := tree.GetContainerPath(configRoot + "/bgp").Get("rate")
	return limited
}
