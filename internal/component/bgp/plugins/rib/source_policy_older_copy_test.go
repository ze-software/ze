// Design: docs/architecture/plugin/rib-storage-design.md -- source-policy lifecycle owners
// RFC naming: untagged -- tests machinery RFC 8212 default reject relies on, not the Section 3 verdict itself, which rfc8212_default_reject_test.go and the test/plugin/rfc8212-* carriers prove.

package rib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestSourcePolicyRIBApplyWithdrawsOlderCopy denies a source that replaced a route
// while a client was behind: the change still waits in the client's forward queue, so
// the client was sent the older version.
//
// VALIDATES: the apply withdraws the older copy, and an abort does not send it again,
// because the change that replaced it follows from the queue.
// PREVENTS: a client that keeps a route of a source whose import policy rejects it.
func TestSourcePolicyRIBApplyWithdrawsOlderCopy(t *testing.T) {
	f := newSourcePolicyFixture(t)
	r := f.r
	key := ribOutKey{Prefix: netip.MustParsePrefix("10.1.0.0/24")}
	r.ribOut.UpdateFamily(sourcePolicyDestinationPeerOwner, family.IPv4Unicast, func(_ ribOutKey, entry *ribOutEntry) (bool, bool) {
		entry.SourceMessageID = 99 // The source sent 100 after it.
		return true, false
	})
	sent, held := r.ribOut.Get(sourcePolicyDestinationPeerOwner, family.IPv4Unicast, key)
	require.True(t, held)
	require.Equal(t, uint64(99), sent.SourceMessageID, "setup: the client has the older version")

	require.NoError(t, runSourcePolicy(t, r, rpc.SourcePolicyPrepare, "tx1", f.source, 5, 0))
	require.NoError(t, runSourcePolicy(t, r, rpc.SourcePolicyApply, "tx1", f.source, 5, 6))
	require.Len(t, f.commands, 1, "the older copy is withdrawn")
	require.Contains(t, f.commands[0], "10.1.0.0/24")
	require.Zero(t, r.ribOut.PeerLen(sourcePolicyDestinationPeerOwner))

	require.NoError(t, runSourcePolicy(t, r, rpc.SourcePolicyAbort, "tx1", f.source, 5, 7))
	require.Len(t, f.commands, 1, "the older version is not offered again")
	require.Nil(t, r.sourcePolicy[sourcePolicyPeerOwner].sent, "its reference is released")
}
