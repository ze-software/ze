package fibkernel

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: preservesForwardingState, the answer this plugin gives the BGP
// engine for RFC 4724's Forwarding State bit.
// PREVENTS: Ze telling a peer its forwarding state survived a restart that
// flushed the routes, and the opposite, Ze denying a restart that kept them.
// RFC 4724 Section 4.1 allows the bit only where the state "has indeed been
// preserved", and RFC 4724 Section 4.2 has the peer drop every retained route
// of a family whose bit is clear.

func TestPreservesForwardingState(t *testing.T) {
	tests := []struct {
		name string
		tree map[string]any
		want bool
	}{
		{
			name: "no fib block at all, so the defaults apply",
			tree: map[string]any{},
			want: true,
		},
		{
			name: "configured, flush-on-stop absent",
			tree: fibTree(map[string]any{}),
			want: true,
		},
		{
			name: "configured, flush-on-stop false",
			tree: fibTree(map[string]any{"flush-on-stop": "false"}),
			want: true,
		},
		{
			name: "configured, flush-on-stop true",
			tree: fibTree(map[string]any{"flush-on-stop": "true"}),
			want: false,
		},
		{
			// parseFIBConfig refuses this section, so the daemon never runs
			// with it. False is the answer that claims nothing.
			name: "configured, flush-on-stop unreadable",
			tree: fibTree(map[string]any{"flush-on-stop": "sometimes"}),
			want: false,
		},
		{
			// A leaf arrives as the string the operator wrote, but a test
			// that builds its own map can hold a Go bool and configvalue
			// accepts it.
			name: "configured, flush-on-stop as a bool",
			tree: fibTree(map[string]any{"flush-on-stop": true}),
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, preservesForwardingState(tt.tree))
		})
	}
}

// fibTree wraps a fib/kernel body in the path the config lowering delivers it
// under, which configRoot "fib/kernel" spells as {"fib":{"kernel":{...}}}.
func fibTree(body map[string]any) map[string]any {
	return map[string]any{"fib": map[string]any{"kernel": body}}
}

// VALIDATES: spec-fib-dummy AC-21 -- fibKernelSends, carried by both the
// registry registration and the Stage 1 runner, declares (mpls-fib,
// replay-request) so fib-kernel can ask label sources to replay on open.
// PREVENTS: fib-kernel emitting an undeclared replay-request message.
func TestFIBKernelSendsDeclareLabelReplay(t *testing.T) {
	want := rpc.MessageSendDecl{Message: mplsfibevents.Namespace + ":" + mplsfibevents.EventReplayRequest}
	assert.Contains(t, fibKernelSends(), want)

	reg := registry.Lookup(pluginName)
	require.NotNil(t, reg, "fib-kernel must be registered by init()")
	assert.Contains(t, reg.Sends, want)
}

// VALIDATES: fib-kernel declares the order-only edge to bgp-rib, whose selection
// events hold its stale sweep, and declares no dependency on it.
// PREVENTS: an undeclared coupling (./le plugin coupling check), and the opposite
// mistake, a FIB writer that loads the BGP RIB on a router running no BGP.
func TestFIBKernelStartsAfterTheBGPRIB(t *testing.T) {
	reg := registry.Lookup(pluginName)
	require.NotNil(t, reg)
	assert.Contains(t, reg.StartAfter, "bgp-rib")
	assert.NotContains(t, reg.Dependencies, "bgp-rib")
	assert.NotContains(t, reg.OptionalDependencies, "bgp-rib")
}

// VALIDATES: AC-18 -- fib-kernel starts after the plugin that publishes the
// network instances, so its stale sweep knows each instance's table, and it
// declares no dependency on that plugin.
// PREVENTS: a sweep that starts before the instances are published and removes
// the routes of every instance with those of the default one.
func TestFIBKernelStartsAfterTheNetworkInstances(t *testing.T) {
	reg := registry.Lookup(pluginName)
	require.NotNil(t, reg)
	assert.Contains(t, reg.StartAfter, "network-instance")
	assert.NotContains(t, reg.Dependencies, "network-instance")
	assert.NotContains(t, reg.OptionalDependencies, "network-instance")
}
