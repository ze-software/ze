// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, forwarded routes
// RFC: standards/rfc/short/rfc7606.md -- Section 7.2, a malformed AS_PATH
// Related: withheld_owner_test.go -- TestForwardBadASPathWithdrawsTheHeldRoute, the path the rail rewrites
// Related: forward_withdrawal_ownership_test.go -- ownershipRailFixture

package reactor

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestForwardPolicyBadASPathWithdrawsTheHeldRoute relays a route to an internal peer,
// then a version of it that a filter answers with a raw UPDATE whose AS_PATH is
// malformed. No step of the rail changes the path toward such a peer.
//
// VALIDATES: RFC 7606 Section 7.2: "An UPDATE message with a malformed AS_PATH attribute
// SHALL be handled using the approach of "treat-as-withdraw"." On both rails the peer is
// sent the withdrawal of the version it holds, and the refusal is counted once.
// PREVENTS: the malformed path sent as the filter wrote it.
// Break: Fails when forwardUpdateCore, for "cached", or reactorForwardRSSection, for
// "direct", does not ask payloadASPathMalformed about a raw answer.
func TestForwardPolicyBadASPathWithdrawsTheHeldRoute(t *testing.T) {
	good := []byte{0x40, 2, 6, 2, 1, 0, 0, 0xfd, 0xe9}
	bad := []byte{0x40, 2, 6, 1, 5, 0, 0, 0xfd, 0xe9}
	second := []byte{0x80, 4, 4, 0, 0, 0, 2} // The MED of version 2.
	for _, rail := range refusedUpdateRails {
		t.Run(rail, func(t *testing.T) {
			f := ownershipRailNew(t, nil)
			fam := family.IPv4Unicast
			filter := &answerTransport{reads: []string{rpc.FilterFieldRaw}, answer: func(input rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
				if !bytes.Contains(input.Raw, second) {
					return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
				}
				return rpc.FilterUpdateOutput{Action: rpc.FilterModify, Raw: bytes.Replace(input.Raw, good, bad, 1)}
			}}
			f.r.filterTransportSeam = filter
			f.r.orderedEgressSteps = buildOrderedEgressSteps()
			f.destination.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, "raw")
			f.destination.refreshForwardFacts()
			require.False(t, f.destination.forwardFacts().isEBGP, "setup: the peer is internal")

			f.send(t, rail, f.source, f.ctxID, ownershipRailBody(fam, false, syncOrderPrefixWire, 1))
			body := ownershipRailBody(fam, false, syncOrderPrefixWire, 2)
			require.Equal(t, 1, bytes.Count(body, good), "setup: the body carries the path")
			require.Equal(t, 1, bytes.Count(body, second), "setup: the body carries the MED")
			f.send(t, rail, f.source, f.ctxID, body)
			f.markerWithContext(t, rail, f.ctxID, 90)
			require.Equal(t, 3, filter.calls(), "setup: the filter judged each UPDATE once")

			ctx := bgpctx.Registry.Get(f.ctxID)
			got := refusedUpdateEvents(t, f.conn.written(), ctx, fam, message.MaxMsgLen)
			require.Len(t, got, 2, "the announcement, then its withdrawal: %+v", got)
			require.False(t, got[0].withdraw)
			require.Equal(t, byte(1), got[0].origin)
			require.True(t, got[1].withdraw)
			require.Equal(t, got[0].key, got[1].key)
			require.Equal(t, uint64(1), refusedPathCount(f.destination, forwardASPathFailed))
		})
	}
}
