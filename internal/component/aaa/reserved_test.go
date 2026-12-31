// Design: docs/architecture/aaa-tacacs.md -- the callers that no operator is behind
// Related: reserved.go -- IsInternalCaller

package aaa

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// VALIDATES: IsInternalCaller answers true for every bus participant, one with an
// empty endpoint name included, and for the exact internal RPC caller.
// PREVENTS: an operator whose commands no remote server sees, because a reserved
// name that carries operator commands, or a name that only looks like an internal
// one, is taken for an internal caller.
func TestIsInternalCaller(t *testing.T) {
	for _, internal := range []string{
		ReservedInternalPluginPrefix + "bgp-rs",
		ReservedInternalPluginPrefix,
		ReservedInternalRPCIdentity,
	} {
		assert.True(t, IsInternalCaller(internal), "%q", internal)
	}
	for _, operator := range []string{
		"",
		"alice",
		"rpc",
		"plugin:bgp-rs",
		ReservedSharedAPIUsername,
		ReservedInternalPrefix + "fleet-relay",
		ReservedInternalPrefix,
		ReservedInternalPrefix + "plugin",
		ReservedInternalRPCIdentity + ":extra",
	} {
		assert.False(t, IsInternalCaller(operator), "%q", operator)
	}
}
