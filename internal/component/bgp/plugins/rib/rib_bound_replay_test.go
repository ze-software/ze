// Design: docs/architecture/plugin/rib-storage-design.md -- exact destination replay.
package rib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBoundReplayRetiredSession proves an old request cannot replay to its replacement.
// VALIDATES: A replay chooses both the captured owner and its current session token.
// PREVENTS: Reload or reconnect moving an operator's replay to an unintended session.
func TestBoundReplayRetiredSession(t *testing.T) {
	r := newTestRIBManager(t)
	r.peerUp[3] = true
	r.peerMeta[3] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1"), refreshOwner: 3, refreshSession: 11}
	request, err := parseBoundReplay([]string{"3", "10", "ipv4/unicast"})
	require.NoError(t, err)
	result := r.replayBound(request)
	assert.Equal(t, "skipped", result.Result)
	assert.Contains(t, result.Reason, "no longer owns")
}

// TestBoundReplayRefusesUnboundTarget exercises the raw RIB command entry point.
// VALIDATES: Empty and zero session tuples are rejected before selecting routes.
// PREVENTS: An incomplete replay request falling back to address-only delivery.
func TestBoundReplayRefusesUnboundTarget(t *testing.T) {
	r := newTestRIBManager(t)
	for _, args := range [][]string{nil, {"3", "0", "ipv4/unicast"}, {"0", "11", "ipv4/unicast"}, {"3", "11", "missing"}} {
		status, _, err := r.boundReplayCommand("", args)
		require.Error(t, err, args)
		assert.Equal(t, statusError, status)
	}
}
