//go:build linux

// Design: docs/architecture/route-selection.md -- connected routes the BGP RIB resolves next hops through
// Related: register.go -- the registration that declares this edge
// Related: register_connected_other.go -- the same declaration where no interface backend exists
// Related: rib_next_hop.go -- nextHopResolved, which reads the routes this edge supplies

package rib

// connectedPlugin is the registration name of the connected routes plugin
// (internal/plugins/connected), which publishes the prefix of every interface
// address into the shared Loc-RIB.
const connectedPlugin = "connected"

// ribOptionalDependencies makes the BGP RIB load the connected routes plugin
// with it, so a received next hop on a directly connected subnet resolves with
// no `connected { }` block in the config. An operator who writes the block gets
// the same single instance, because dependency resolution adds a name once.
//
// RFC 4271 Section 3.2: "The Routing Table accumulates routes to directly
// connected networks, static routes, routes learned from the IGP protocols,
// and routes learned from BGP."
//
// The edge is optional and names no ConfigNeed, so it is pulled whenever
// connected is registered, and a build without connected still runs the RIB.
//
// It is declared on Linux only. Connected learns addresses from the interface
// component, which it pulls, and that component has an OS backend on Linux
// alone (internal/component/iface/default_linux.go and default_other.go).
// Elsewhere the pull would start an interface component that refuses the boot
// for want of a backend, and connected would have no address to publish.
// TestBGPRIBPullsConnectedWhereAnInterfaceBackendExists
// (internal/component/plugin/all) compares this declaration with that default.
var ribOptionalDependencies = []string{connectedPlugin}
