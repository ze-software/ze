// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: predicate.go -- interfaceMPLSEnabled

package kernelcap

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/iface/ifacekind"
)

// VALIDATES: spec-vrf-3-linux-instances AC-15: `mpls { enabled true }` on a unit of a
// cross-connect port asks the kernel to forward MPLS, as it does on any other interface.
// PREVENTS: a kernel with no MPLS that Ze accepts because the only interface with MPLS
// is a port, whose units are one level deeper than those of a veth end.
//
// MUTATION: make interfaceMPLSEnabled read the units of each list entry in place of
// config.AllInterfaceEntries, and the first case fails.
func TestMPLSInUseOnACrossConnectPort(t *testing.T) {
	// The interface component registers the kind, and this binary may not link it.
	if err := ifacekind.Register("cross-connect", ifacekind.Names{PortList: "port"}); err != nil && !errors.Is(err, ifacekind.ErrRegistered) {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		kernelFIB bool
		enabled   string
		want      bool
	}{
		{"enabled", true, "true", true},
		{"not enabled", true, "false", false},
		{"no kernel FIB", false, "true", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := config.NewTree()
			if tc.kernelFIB {
				tree.GetOrCreateContainer("fib").GetOrCreateContainer("kernel")
			}
			unit := config.NewTree()
			unit.GetOrCreateContainer("mpls").Set("enabled", tc.enabled)
			blue := config.NewTree()
			blue.AddListEntry("unit", "0", unit)
			pair := config.NewTree()
			pair.AddListEntry("port", "rb-red", config.NewTree())
			pair.AddListEntry("port", "rb-blue", blue)
			tree.GetOrCreateContainer("interface").AddListEntry("cross-connect", "rb", pair)

			if got := MPLSInUse(tree); got != tc.want {
				t.Errorf("MPLSInUse = %v, want %v", got, tc.want)
			}
		})
	}
}
