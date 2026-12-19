//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: dialer.go -- the client opens PPPoX independently of the access concentrator

package pppoeclient

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

func init() {
	kernelcap.MustRegisterModule("pppoe-client", "iface", "CONFIG_PPPOE", "pppoe",
		"interface pppoe-client", clientSessionInUse)
}

func clientSessionInUse(tree *config.Tree) bool {
	iface := tree.GetContainerPath("interface")
	if iface == nil {
		return false
	}
	if backend, set := iface.Get("backend"); set && backend != "kernel" {
		return false
	}
	return len(iface.GetList("pppoe-client")) > 0
}
