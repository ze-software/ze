//go:build !linux

// Design: docs/architecture/route-selection.md -- connected routes the BGP RIB resolves next hops through
// Related: register.go -- the registration that declares this edge
// Related: register_connected_linux.go -- the same declaration where an interface backend exists

package rib

// ribOptionalDependencies is empty off Linux, so the BGP RIB pulls no connected
// routes plugin there. The interface component has no OS backend on these
// systems (internal/component/iface/default_other.go): connected would have no
// address to publish, and the interface component it pulls refuses the boot for
// want of a backend. A next hop on a connected subnet therefore stays
// unresolved here until a route to it is installed another way.
// TestBGPRIBPullsConnectedWhereAnInterfaceBackendExists
// (internal/component/plugin/all) compares this declaration with that default.
var ribOptionalDependencies []string
