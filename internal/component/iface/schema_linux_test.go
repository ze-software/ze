//go:build linux

package iface

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// TestIfaceYANGDHCPBackendAnnotation verifies the commit-time feature gate
// annotations on unit-level DHCP containers:
//   - ipv4/dhcp carries ze:backend "kernel" so DHCPv4 stays kernel-only under
//     interface backend vpp;
//   - ipv6/dhcpv6 carries NO ze:backend annotation so it is accepted on
//     VPP-capable interface kinds while inheriting enclosing ze:backend
//     "kernel" gates on kernel-only kinds (veth, pppoe-client) via
//     walkBackendNode narrowest-wins.
//
// The ipv4/ipv6 containers are present on every OS (interface addressing is
// OS-portable config, edited anywhere and applied on the Linux target), so the
// assertion itself is platform-independent; it lives in a linux-tagged file
// alongside the rest of the iface schema assertions.
//
// VALIDATES: the four-case verifier extension (see iface-vpp-rejects-dhcp.ci)
// and spec-dhcpv6-dad-on-vpp AC-7 (see iface-vpp-accepts-dhcpv6.ci).
// PREVENTS: a future YANG edit silently dropping ze:backend "kernel" from
// ipv4/dhcp, or setting ze:backend "kernel vpp" on ipv6/dhcpv6 (which would
// override enclosing kernel-only gates on veth and pppoe-client).
func TestIfaceYANGDHCPBackendAnnotation(t *testing.T) {
	s, err := config.YANGSchema()
	require.NoError(t, err)

	iface := s.Get("interface")
	require.NotNil(t, iface, "interface container missing from schema")
	ifaceCN, ok := iface.(*config.ContainerNode)
	require.True(t, ok, "interface must be a container")

	// dhcp / dhcpv6 live under the per-family containers (ipv4/ipv6) of any
	// unit-bearing list; ethernet's unit list is the canonical site shared
	// with dummy, veth, bridge, tunnel, wireguard, and loopback via
	// `uses interface-unit`. The family nesting matches how config.go parses
	// them and the path asserted by iface-vpp-rejects-dhcp.ci
	// (/interface/ethernet/<name>/unit/<n>/ipv4/dhcp).
	eth := ifaceCN.Get("ethernet")
	require.NotNil(t, eth, "interface.ethernet missing from schema")
	ethList, ok := eth.(*config.ListNode)
	require.True(t, ok, "interface.ethernet must be a list")

	unit := ethList.Get("unit")
	require.NotNil(t, unit, "interface.ethernet.unit missing from schema")
	unitList, ok := unit.(*config.ListNode)
	require.True(t, ok, "interface.ethernet.unit must be a list")

	ipv4Node := unitList.Get("ipv4")
	require.NotNil(t, ipv4Node, "interface.ethernet.unit.ipv4 missing from schema")
	ipv4CN, ok := ipv4Node.(*config.ContainerNode)
	require.True(t, ok, "interface.ethernet.unit.ipv4 must be a container")
	dhcpNode := ipv4CN.Get("dhcp")
	require.NotNil(t, dhcpNode, "interface.ethernet.unit.ipv4.dhcp missing from schema")
	dhcpCN, ok := dhcpNode.(*config.ContainerNode)
	require.True(t, ok, "interface.ethernet.unit.ipv4.dhcp must be a container")
	assert.Equal(t, []string{"kernel"}, dhcpCN.Backend,
		"interface.ethernet.unit.ipv4.dhcp must carry ze:backend \"kernel\"")

	ipv6Node := unitList.Get("ipv6")
	require.NotNil(t, ipv6Node, "interface.ethernet.unit.ipv6 missing from schema")
	ipv6CN, ok := ipv6Node.(*config.ContainerNode)
	require.True(t, ok, "interface.ethernet.unit.ipv6 must be a container")
	dhcpv6Node := ipv6CN.Get("dhcpv6")
	require.NotNil(t, dhcpv6Node, "interface.ethernet.unit.ipv6.dhcpv6 missing from schema")
	dhcpv6CN, ok := dhcpv6Node.(*config.ContainerNode)
	require.True(t, ok, "interface.ethernet.unit.ipv6.dhcpv6 must be a container")
	assert.Empty(t, dhcpv6CN.Backend,
		"interface.ethernet.unit.ipv6.dhcpv6 must carry no ze:backend annotation so it works on VPP and inherits enclosing kernel-only gates")

	for _, kernelKind := range []string{"veth", "pppoe-client"} {
		kindNode := ifaceCN.Get(kernelKind)
		require.NotNilf(t, kindNode, "interface.%s missing from schema", kernelKind)
		kindList, ok := kindNode.(*config.ListNode)
		require.Truef(t, ok, "interface.%s must be a list", kernelKind)
		assert.Equalf(t, []string{"kernel"}, kindList.Backend,
			"interface.%s must retain ze:backend \"kernel\" so dhcpv6 inherits its kernel-only gate", kernelKind)
	}
}
