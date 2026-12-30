// Design: docs/architecture/plugin/rib-storage-design.md -- a sent copy that an earlier connection of its source received
// Related: rib_source_mutation.go -- sentBehindSourceLocked
// Related: rib_source_commands.go -- the two source commands that mark sent copies
// Related: rib_source_auxiliary_test.go -- the withdrawal of such a copy when the retention ends

package rib

import (
	"net/netip"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/family"
)

const (
	earlierCopySource      = uint64(1294)
	earlierCopyDestination = uint64(2294)
	earlierCopyFirst       = uint64(41) // The connection that was lost first.
	earlierCopySecond      = uint64(42) // The connection that was lost last.
	earlierCopyThird       = uint64(43)

	// grSourceCommandRoute stores a route as message receipt+1000.
	earlierCopyFirstReceipt  = uint64(8294)
	earlierCopySecondReceipt = uint64(8295)
	earlierCopyFirstMessage  = earlierCopyFirstReceipt + 1000
	earlierCopySecondMessage = earlierCopySecondReceipt + 1000
)

var earlierCopyAddress = netip.MustParseAddr("192.0.2.238")

// earlierCopySent records that the destination was sent prefix/8 as the source's
// message on connection. The receipt of the copy is the prefix octet.
func earlierCopySent(t *testing.T, r *RIBManager, addPath bool, connection, message uint64, prefix byte) {
	t.Helper()
	raw := []byte{8, prefix}
	if addPath {
		raw = append([]byte{0, 0, 0, prefix}, raw...)
	}
	event := nativeSentEvent(t, netip.MustParseAddr("192.0.2.239"), earlierCopyDestination, earlierCopySource,
		family.IPv4Unicast, raw, nativeSentAttrs(), addPath, false)
	event.MsgID = uint64(prefix)
	event.RouteMeta["source-peer"] = earlierCopyAddress.String()
	event.RouteMeta[bgptypes.SourceConnectionMeta] = strconv.FormatUint(connection, 10)
	event.RouteMeta[bgptypes.ReplaySourceMessageMeta] = float64(message)
	r.handleSent(event)
}

// earlierCopyOffer is what a resend hands the export policy of the destination for one
// route: its stale level, nil for a fresh route, and whether it carries LLGR_STALE.
type earlierCopyOffer struct {
	level     any
	llgrStale bool
}

// earlierCopyResend sends the destination its routes again, as the start of the
// long-lived period does, and answers the offer of each by the receipt of its copy.
func earlierCopyResend(t *testing.T, r *RIBManager) map[string]earlierCopyOffer {
	t.Helper()
	r.peerMu.RLock()
	groups := r.collectGroupedRibOutRoutes(earlierCopyDestination)
	r.peerMu.RUnlock()
	offers := make(map[string]earlierCopyOffer)
	r.updateHook = func(_ string, meta map[string]any) {
		if meta == nil {
			return // A cursor reset or terminator, not a route.
		}
		receipt, named := meta[bgptypes.SentOwnerMessageMeta].(string)
		require.True(t, named)
		attributes, recorded := meta[bgptypes.PrePolicyAttributesMeta].(string)
		require.True(t, recorded)
		// The COMMUNITIES attribute with the one value 0xFFFF0006.
		offers[receipt] = earlierCopyOffer{level: meta[metaKeyStale], llgrStale: strings.Contains(attributes, "c00804ffff0006")}
	}
	resent, refused := r.resendRoutesWithCursor(uncapturedDestination("192.0.2.239"), groups)
	require.Zero(t, refused)
	require.Len(t, offers, resent)
	return offers
}

// TestLongLivedStartMarksCopyOfEarlierConnection loses a peer twice. The peer sent its
// routes again in between, and was lost before a destination was sent them, so the
// destination still holds a copy from the first connection.
//
// RFC 9494 Section 4.3: "The route SHOULD NOT be advertised to any neighbor from
// which the Long-Lived Graceful Restart Capability has not been received."
// RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed when the
// route is further advertised."
//
// VALIDATES: at the long-lived start the resend offers that copy at level 2 with
// LLGR_STALE, to a client with ADD-PATH and to one without. Level 2 is what export
// policy withholds from a neighbor without LLGR, and a neighbor with LLGR gets the
// community. A copy whose path the first connection still holds keeps its own marks,
// and a copy of a newer version stays fresh.
// PREVENTS: a long-lived stale route sent as an ordinary one.
// MUTATION: sentBehindSourceLocked answers false; the copy is then offered at level 1
// with no community.
// MUTATION: sentBehindSourceLocked does not ask source.matchesReceived; the copy that
// the first connection still holds is then raised too.
func TestLongLivedStartMarksCopyOfEarlierConnection(t *testing.T) {
	for _, addPath := range []bool{false, true} {
		t.Run("add-path "+strconv.FormatBool(addPath), func(t *testing.T) {
			r, _ := sourceLeaseTestRIB(t, true)
			t.Cleanup(r.ribOut.ReleaseAll)
			// 70 is sent again on the second connection. 73 is not.
			for _, prefix := range []byte{70, 73} {
				grSourceCommandRoute(t, r, earlierCopyAddress, earlierCopySource, earlierCopyFirst, earlierCopyFirstReceipt, prefix, nil)
				earlierCopySent(t, r, addPath, earlierCopyFirst, earlierCopyFirstMessage, prefix)
			}
			grSourceCommandRun(t, r, "retain-routes", earlierCopySource, earlierCopyFirst, "on-down", "families", "ipv4/unicast")
			grSourceCommandRun(t, r, "mark-stale", earlierCopySource, earlierCopyFirst, "restart-time", "120")

			for _, prefix := range []byte{70, 71, 72} {
				grSourceCommandRoute(t, r, earlierCopyAddress, earlierCopySource, earlierCopySecond, earlierCopySecondReceipt, prefix, nil)
			}
			earlierCopySent(t, r, addPath, earlierCopySecond, earlierCopySecondMessage, 71)
			earlierCopySent(t, r, addPath, earlierCopyThird, earlierCopySecondMessage+1, 72)
			grSourceCommandRun(t, r, "retain-routes", earlierCopySource, earlierCopySecond, "on-down", "families", "ipv4/unicast")
			grSourceCommandRun(t, r, "mark-stale", earlierCopySource, earlierCopySecond, "restart-time", "120")

			// The long-lived start, as bgp-gr dispatches it.
			grSourceCommandRun(t, r, "attach-community", earlierCopySource, earlierCopySecond, "family", "ipv4/unicast", "community", "ffff0006")
			grSourceCommandRun(t, r, "mark-stale", earlierCopySource, earlierCopySecond, "restart-time", "0", "stale-level", "2", "family", "ipv4/unicast")

			require.Equal(t, map[string]earlierCopyOffer{
				"70": {level: storage.DepreferenceThreshold, llgrStale: true}, // From the first connection, behind the second.
				"71": {level: storage.DepreferenceThreshold, llgrStale: true}, // Control: from the second connection.
				"72": {},                                                      // A newer version, from the third connection.
				"73": {level: uint8(1)},                                       // The first connection still holds its path.
			}, earlierCopyResend(t, r))
		})
	}
}

// TestLaterLossKeepsLongLivedCopy loses a peer in its long-lived period, and again
// before a destination was sent the routes that the peer had sent once more.
//
// VALIDATES: the mark of the second loss, at level 1, leaves the copy of the first
// connection at level 2 with LLGR_STALE.
// PREVENTS: a copy that carries LLGR_STALE offered below the long-lived level.
// MUTATION: markPhysicalSourceCommand drops the comparison of the two levels.
func TestLaterLossKeepsLongLivedCopy(t *testing.T) {
	r, _ := sourceLeaseTestRIB(t, true)
	t.Cleanup(r.ribOut.ReleaseAll)
	grSourceCommandRoute(t, r, earlierCopyAddress, earlierCopySource, earlierCopyFirst, earlierCopyFirstReceipt, 70, nil)
	earlierCopySent(t, r, false, earlierCopyFirst, earlierCopyFirstMessage, 70)
	grSourceCommandRun(t, r, "retain-routes", earlierCopySource, earlierCopyFirst, "on-down", "families", "ipv4/unicast")
	grSourceCommandRun(t, r, "mark-stale", earlierCopySource, earlierCopyFirst, "restart-time", "0")
	grSourceCommandRun(t, r, "attach-community", earlierCopySource, earlierCopyFirst, "family", "ipv4/unicast", "community", "ffff0006")

	grSourceCommandRoute(t, r, earlierCopyAddress, earlierCopySource, earlierCopySecond, earlierCopySecondReceipt, 70, nil)
	grSourceCommandRun(t, r, "retain-routes", earlierCopySource, earlierCopySecond, "on-down", "families", "ipv4/unicast")
	grSourceCommandRun(t, r, "mark-stale", earlierCopySource, earlierCopySecond, "restart-time", "120")

	require.Equal(t, map[string]earlierCopyOffer{"70": {level: storage.DepreferenceThreshold, llgrStale: true}}, earlierCopyResend(t, r))
}
