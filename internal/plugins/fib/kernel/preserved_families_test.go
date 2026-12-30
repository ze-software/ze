// Related: register.go -- preservesForwardingState, preservedFamilies
// Related: forwarding_held.go -- heldForwardingState

package fibkernel

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
)

// Goal: the kernel writer answers for the configuration it runs with, also when
// the engine loaded it and no `fib { kernel { } }` block is written.
// Method: ask the registry, as BGP does, with this plugin as the writer that runs.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D16, "The writer that runs".
// PREVENTS: a router with static routes and no fib block whose neighbors drop
// routes that the kernel still forwards.
func TestForwardingStatePreservedAsksWritersThatRun(t *testing.T) {
	both := []family.Family{family.IPv4Unicast, family.IPv6Unicast}
	for _, tc := range []struct {
		name    string
		tree    map[string]any
		writers []string
		want    []family.Family
	}{
		{"loaded by the engine", map[string]any{"static": map[string]any{}}, []string{pluginName}, both},
		{"written", fibTree(map[string]any{}), []string{pluginName}, both},
		{"flushes at the stop", fibTree(map[string]any{"flush-on-stop": "true"}), []string{pluginName}, nil},
		{"malformed", fibTree(map[string]any{"flush-on-stop": "sometimes"}), []string{pluginName}, nil},
		{"does not run", fibTree(map[string]any{}), nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want != nil, registry.ForwardingStatePreserved(tc.tree, tc.writers))
			assert.Equal(t, tc.want, registry.PreservedFamilies(tc.tree, tc.writers))
		})
	}
}
