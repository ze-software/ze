//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: dialer.go -- the client opens PPPoX independently of the access concentrator

package pppoeclient

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

func init() {
	kernelcap.MustRegisterModule(kernelcap.Capability{
		Subsystem: "pppoe-client", Component: "iface", Kernel: "CONFIG_PPPOE", Modules: []string{"pppoe"},
		ConfigLeaf: "interface pppoe-client", InUse: clientSessionInUse,
		CodeAbsent: "doctor-pppoe-client-unavailable", CodeUnknown: "doctor-pppoe-client-unknown",
	})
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
