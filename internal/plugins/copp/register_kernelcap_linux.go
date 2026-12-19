//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: translate.go -- control-plane protection uses connection states even without a rate limit

package copp

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

func init() {
	const leaf = "control-plane-protection bgp"
	kernelcap.MustRegisterModule("copp-tables", "copp", "CONFIG_NF_TABLES", "nf_tables", leaf, coppTablesInUse)
	kernelcap.MustRegisterOption("copp-inet", "copp", "CONFIG_NF_TABLES_INET", leaf, coppTablesInUse)
	kernelcap.MustRegisterModule("copp-tracking", "copp", "CONFIG_NF_CONNTRACK", "nf_conntrack", leaf, coppTablesInUse)
	kernelcap.MustRegisterModule("copp-ct", "copp", "CONFIG_NFT_CT", "nft_ct", leaf, coppTablesInUse)
	kernelcap.MustRegisterModule("copp-limit", "copp", "CONFIG_NFT_LIMIT", "nft_limit", leaf+" rate", coppRateInUse)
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
