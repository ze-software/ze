// Design: docs/architecture/fib/README.md -- the families a FIB writer declares
// Related: register.go -- the registration of fib-vpp

package fibvpp

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
)

// Goal: ze knows that a router with VPP forwards for IPv4 and IPv6 unicast, and
// never tells a neighbor that the routes in VPP survived a restart, also when a
// writer beside fib-vpp keeps its own.
// Method: ask the registry both questions about the shipped registration, alone and
// beside a stand-in for fib-kernel, which keeps the same two families. The stand-in
// alone is the control.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-33 (e) for the VPP data plane,
// and D16, "The writer that runs" and "The rule for F": fib-vpp does not claim to
// preserve, so no writer beside it can claim for both.
// PREVENTS: a doctor that is silent about `forwarding-state-always` on a router that
// forwards through VPP, and a declaration that turns into a Forwarding State bit.
func TestFibVPPDeclaresItsFamiliesAndPreservesNone(t *testing.T) {
	writers := []string{"fib-vpp"}
	unicast := []family.Family{family.IPv4Unicast, family.IPv6Unicast}
	for _, fam := range unicast {
		assert.Equal(t, writers, registry.WritersDeclaringFamily(writers, fam), fam.String())
	}

	reg := registry.Lookup("fib-vpp")
	require.NotNil(t, reg)
	assert.Nil(t, reg.PreservesForwardingState)
	for _, tree := range []map[string]any{{}, {"fib": map[string]any{"vpp": map[string]any{}}}} {
		assert.False(t, registry.ForwardingStatePreserved(tree, writers))
		assert.Empty(t, registry.PreservedFamilies(tree, writers))
	}

	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	const keeper = "test-keeping-writer"
	require.NoError(t, registry.Register(registry.Registration{
		Name: keeper, Description: "a writer that keeps its routes at a stop",
		RunEngine:                func(net.Conn) int { return 0 },
		CLIHandler:               func([]string) int { return 0 },
		ProgramsFIB:              true,
		ForwardingStateFamilies:  unicast,
		PreservesForwardingState: func(map[string]any) bool { return true },
	}))
	both := []string{keeper, "fib-vpp"}
	assert.Equal(t, unicast, registry.PreservedFamilies(nil, []string{keeper}))
	assert.Empty(t, registry.PreservedFamilies(nil, both))
	for _, fam := range unicast {
		assert.Equal(t, writers, registry.WritersLosingFamily(nil, both, fam), fam.String())
	}
	assert.True(t, registry.ForwardingStatePreserved(nil, both), "the other writer's routes are still there to put back")
}
