//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- configuration-driven kernel requirements
// Related: register_kernelcap_linux.go -- registrations under test

package static

import (
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

// VALIDATES: Named routes follow the interface backend. Main routes and those of a
// network instance follow the FIB.
// PREVENTS: Requiring IPv4 multipath for a single hop, IPv6 or an in-memory FIB. Also a
// kernel without multipath that passes the check with two next hops in an instance.
//
// MUTATION: drop the loop over the instances in staticMultipathInUse, and "instance
// implicit FIB" is not in use. Move the loop above the FIB condition, and "instance dummy
// FIB" is in use.
func TestStaticKernelCapabilities(t *testing.T) {
	const v4 = "192.0.2.0/24"
	const v6 = "2001:db8::/32"
	for _, tc := range []struct {
		name, prefix, backend, fib string
		named, mixed               bool
		table4, table6, multipath  bool
		instance                   bool
	}{
		{"main single", v4, "", "", false, false, false, false, false, false},
		{"implicit FIB", v4, "", "", false, true, false, false, true, false},
		{"explicit FIB", v4, "kernel", "kernel", false, true, false, false, true, false},
		{"dummy FIB", v4, "", "dummy", false, true, false, false, false, false},
		{"named single", v4, "", "", true, false, true, false, false, false},
		{"named direct", v4, "", "dummy", true, true, true, false, true, false},
		{"named IPv6", v6, "", "", true, true, false, true, false, false},
		{"named VPP", v4, "vpp", "", true, true, false, false, false, false},
		{"main VPP", v4, "vpp", "", false, true, false, false, false, false},
		{"instance single", v4, "", "", false, false, false, false, false, true},
		{"instance implicit FIB", v4, "", "", false, true, false, false, true, true},
		{"instance dummy FIB", v4, "", "dummy", false, true, false, false, false, true},
	} {
		tree := config.NewTree()
		if tc.backend != "" {
			tree.GetOrCreateContainer("interface").Set("backend", tc.backend)
		}
		if tc.fib != "" {
			tree.GetOrCreateContainer("fib").GetOrCreateContainer(tc.fib)
		}
		parent := config.NewTree()
		switch {
		case tc.named:
			table := config.NewTree()
			table.Set("id", "101")
			table.SetContainer("static", parent)
			tree.GetOrCreateContainer("routing").AddListEntry("table", "blue", table)
		case tc.instance:
			instance := config.NewTree()
			instance.Set("table", "1001")
			instance.SetContainer("static", parent)
			tree.GetOrCreateContainer("network").AddListEntry("instance", "red", instance)
		default:
			tree.GetOrCreateContainer("static").AddListEntry("table", "default", parent)
		}
		route := config.NewTree()
		next := route.GetOrCreateContainer("next")
		gateway := "198.51.100.1"
		if tc.prefix == v6 {
			gateway = "2001:db8:1::1"
		}
		next.AddListEntry("hop", gateway, config.NewTree())
		if tc.mixed {
			next.AddListEntry("interface", "eth1", config.NewTree())
		}
		parent.AddListEntry("route", tc.prefix, route)
		want := map[string]bool{
			"static-table-ipv4":     tc.table4,
			"static-table-ipv6":     tc.table6,
			"static-multipath-ipv4": tc.multipath,
		}
		for _, capability := range kernelcap.Capabilities() {
			use, owned := want[capability.Subsystem]
			if !owned {
				continue
			}
			if got := capability.InUse(tree); got != use {
				t.Errorf("%s: %s in use = %t, want %t", tc.name, capability.Subsystem, got, use)
			}
			delete(want, capability.Subsystem)
		}
		if len(want) != 0 {
			t.Fatalf("missing static registrations: %v", want)
		}
	}
}
