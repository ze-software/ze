//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: groups.go -- each active VRRP group needs a virtual MAC device

package vrrp

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

func init() {
	kernelcap.MustRegisterModule(kernelcap.Capability{
		Subsystem: "vrrp-macvlan", Component: "vrrp", Kernel: "CONFIG_MACVLAN", Modules: []string{"macvlan"},
		ConfigLeaf: "interface unit ipv4 or ipv6 vrrp group", InUse: vrrpMacvlanInUse,
		CodeAbsent: "doctor-vrrp-macvlan-unavailable", CodeUnknown: "doctor-vrrp-macvlan-unknown",
	})
}

// The YANG augments decide which kinds of interface can have groups.
func vrrpMacvlanInUse(tree *config.Tree) bool {
	if tree == nil {
		return false
	}
	block := tree.GetContainer(configRoot)
	if block == nil {
		return false
	}
	if backend, ok := block.Get("backend"); ok && backend != "kernel" {
		return false
	}
	for _, kind := range block.ListNames() {
		for _, entry := range block.GetList(kind) {
			if entry == nil {
				continue
			}
			for _, unit := range entry.GetList("unit") {
				for _, path := range []string{"ipv4/vrrp", "ipv6/vrrp"} {
					if v := unit.GetContainerPath(path); v != nil && len(v.GetList("group")) > 0 {
						return true
					}
				}
			}
		}
	}
	return false
}
