// Design: docs/architecture/api/process-protocol.md -- the per-NLRI split of an origin command by Path Identifier.
// Related: origin_path_rail.go, origin_intake.go -- originPathRail, offerOriginBatch.
package reactor

import (
	"context"
	"encoding/binary"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// pathRailFixture is a selected-writer peer whose ordinary owner is a deciding
// plugin that takes origin intake, with every offer that plugin received.
type pathRailFixture struct {
	f      *selectedWriterFixture
	mu     sync.Mutex
	offers []rpc.OriginIntakeInput
}

// newPathRailFixture builds the peer. mode is the ADD-PATH direction the peer
// advertises for IPv4 unicast (AddPathNone advertises no ADD-PATH capability);
// the session negotiates ADD-PATH send exactly when mode includes send.
func newPathRailFixture(t *testing.T, ctx context.Context, name string, mode capability.AddPathMode) *pathRailFixture {
	t.Helper()
	f := newSelectedWriterFixture(t, mode&capability.AddPathSend != 0)
	if mode != capability.AddPathNone {
		f.peer.settings.Capabilities = append(f.peer.settings.Capabilities, &capability.AddPath{Families: []capability.AddPathFamily{{
			AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast, Mode: mode,
		}}})
	}
	pf := &pathRailFixture{f: f}
	host := startControllableOriginProvider(t, ctx, f, name, plugin.BusConfig{},
		func(_ context.Context, in rpc.OriginIntakeInput) (*rpc.UpdateRouteOutput, error) {
			pf.mu.Lock()
			pf.offers = append(pf.offers, rpc.CloneOriginIntake(in))
			pf.mu.Unlock()
			if in.Operation == rpc.OriginIntakeWithdraw {
				return &rpc.UpdateRouteOutput{Withdrawn: 1}, nil
			}
			return &rpc.UpdateRouteOutput{Admissions: []rpc.RouteAdmission{{
				Family:      in.Route.Family,
				KeyNLRI:     in.Route.KeyNLRI,
				Destination: in.Destination,
				PeerOwner:   in.PeerOwner,
				Generation:  in.OriginReceipt,
				Outcome:     rpc.RouteAdmissionRetained,
				Disposition: rpc.RouteAdmissionSuppressedSelection,
			}}}, nil
		},
	)
	destBus := testBusBlockForGrants(
		testPeerEndpointGrant{Name: name, Receive: []string{"state", "refresh", "update-sent"}, Send: []string{"update"}},
	)
	deliveryPeers := []pluginserver.DeliveryPeer{
		testDeliveryPeer("192.0.2.79", "", testBusSourceLease(name)),
		testDeliveryPeer(f.peer.addrString, "", destBus),
	}
	require.NoError(t, host.UpdateDeliveryGraphWithEndpoints(bgpevents.Namespace, deliveryPeers,
		buildTestEndpointInputsForPeers(deliveryPeers, host, []pluginserver.BusParticipantInput{testBusEndpointAll(name)})))
	f.peer.settings.Bus = destBus
	configured, err := host.ResolveDisseminationOwnerForPeer(testDeliveryPeer(f.peer.addrString, "", destBus), SelectedDisseminationRole)
	require.NoError(t, err)
	f.peer.settings.DisseminationOwner = configured
	f.peer.refreshForwardFacts()
	return pf
}

func (pf *pathRailFixture) offered() []rpc.OriginIntakeInput {
	pf.mu.Lock()
	defer pf.mu.Unlock()
	return append([]rpc.OriginIntakeInput(nil), pf.offers...)
}

// pathRailBatch is one IPv4 unicast origin command over nlris.
func pathRailBatch(nlris ...nlri.NLRI) bgptypes.NLRIBatch {
	input := selectedOriginBuildInput()
	return bgptypes.NLRIBatch{
		Family:  family.IPv4Unicast,
		NLRIs:   nlris,
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.9")),
		Wire:    attribute.NewAttributesWire(input.attributes, input.attributeContext),
	}
}

func pathRailINET(prefix string, pathID uint32, hasPathID bool) nlri.NLRI {
	return nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix(prefix), pathID, hasPathID)
}

// pathRailFields splits an IPv4 unicast UPDATE body into its Withdrawn Routes
// field and its NLRI field (RFC 4271 Section 4.3).
func pathRailFields(t *testing.T, body []byte) (withdrawn, routes []byte) {
	t.Helper()
	require.GreaterOrEqual(t, len(body), 4, "an UPDATE body carries both length fields")
	withdrawnLen := int(binary.BigEndian.Uint16(body[0:2]))
	require.GreaterOrEqual(t, len(body), 4+withdrawnLen)
	attrLen := int(binary.BigEndian.Uint16(body[2+withdrawnLen : 4+withdrawnLen]))
	require.GreaterOrEqual(t, len(body), 4+withdrawnLen+attrLen)
	return body[2 : 2+withdrawnLen], body[4+withdrawnLen+attrLen:]
}

// VALIDATES: one command mixing an NLRI with an explicit Path Identifier and an
// NLRI without one, toward a peer that advertises ADD-PATH send, is split per
// NLRI: origin intake receives only the NLRI without a Path Identifier, and the
// peer is named for the direct part, not for the whole batch.
// PREVENTS: the split taken per batch, which sends the whole command to one rail.
func TestOriginPathRailSplitsMixedBatchPerNLRI(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	pf := newPathRailFixture(t, ctx, "path-rail-mixed-provider", capability.AddPathBoth)
	withPath := pathRailINET("10.10.0.0/24", 1, true)
	withoutPath := pathRailINET("10.10.1.0/24", 0, false)
	batch := pathRailBatch(withPath, withoutPath)

	var out rpc.UpdateRouteOutput
	rails, err := pf.f.api.offerOriginBatch(ctx, &batch, plugin.OperatorSender(), []*Peer{pf.f.peer}, rpc.OriginIntakeAnnounce, &out)
	require.NoError(t, err)
	assert.Empty(t, rails.direct, "the batch must not leave intake whole")
	assert.Equal(t, []*Peer{pf.f.peer}, rails.pathDirect, "the peer takes the Path Identifier part on the direct rail")
	offers := pf.offered()
	require.Len(t, offers, 1, "intake receives the NLRI without a Path Identifier, and only it")
	assert.Equal(t, originNativeBytes(withoutPath), offers[0].Route.KeyNLRI)
	assert.False(t, offers[0].Route.SourceAddPath)
	assert.Equal(t, []nlri.NLRI{withPath}, pathIDBatch(&batch).NLRIs, "the direct part holds the NLRI with a Path Identifier")
}

// VALIDATES: an NLRI whose explicit Path Identifier is 0 counts as carrying a
// Path Identifier (RFC 7911 Section 3), so it leaves intake toward an ADD-PATH
// send peer like any other identifier.
// PREVENTS: reading the identifier's value instead of its presence, which keeps
// `path-information 0` in the RIB and collapses it with path 1 (addpath-zero-id-frr).
func TestOriginPathRailCountsExplicitPathIDZero(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	pf := newPathRailFixture(t, ctx, "path-rail-zero-provider", capability.AddPathBoth)
	batch := pathRailBatch(pathRailINET("10.10.0.0/24", 0, true))

	var out rpc.UpdateRouteOutput
	rails, err := pf.f.api.offerOriginBatch(ctx, &batch, plugin.OperatorSender(), []*Peer{pf.f.peer}, rpc.OriginIntakeAnnounce, &out)
	require.NoError(t, err)
	assert.Empty(t, rails.direct)
	assert.Equal(t, []*Peer{pf.f.peer}, rails.pathDirect, "path-information 0 is a Path Identifier")
	assert.Empty(t, pf.offered(), "intake must not receive an NLRI carrying Path Identifier 0")
}

// VALIDATES: the same Path Identifier batch toward a peer that advertises no
// ADD-PATH send for the family stays wholly in origin intake, each NLRI offered
// with its own Path Identifier.
// PREVENTS: splitting on the NLRI alone, which takes routes out of the RIB's
// election toward a peer that can hold only one path per prefix.
func TestOriginPathRailKeepsBatchInRIBWithoutAddPathSend(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	pf := newPathRailFixture(t, ctx, "path-rail-receive-only-provider", capability.AddPathReceive)
	batch := pathRailBatch(pathRailINET("10.10.0.0/24", 1, true), pathRailINET("10.10.0.0/24", 2, true))

	var out rpc.UpdateRouteOutput
	rails, err := pf.f.api.offerOriginBatch(ctx, &batch, plugin.OperatorSender(), []*Peer{pf.f.peer}, rpc.OriginIntakeAnnounce, &out)
	require.NoError(t, err)
	assert.Empty(t, rails.direct)
	assert.Empty(t, rails.pathDirect, "a peer without ADD-PATH send takes nothing on the direct rail")
	offers := pf.offered()
	require.Len(t, offers, 2, "intake receives both NLRIs")
	pathIDs := []uint32{offers[0].Route.SourcePathID, offers[1].Route.SourcePathID}
	assert.ElementsMatch(t, []uint32{1, 2}, pathIDs)
}

// VALIDATES: two API announcements of one prefix with distinct Path Identifiers
// both reach an ADD-PATH send peer, each UPDATE carrying its own identifier,
// and neither enters origin intake.
// PREVENTS: the bgp-addpath-frr red, where bgp-rib elected one origin per prefix
// (electOriginLocked) and the peer received one path.
func TestOriginPathRailSendsBothPathsOfOnePrefix(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	pf := newPathRailFixture(t, ctx, "path-rail-two-paths-provider", capability.AddPathBoth)
	pf.f.conn.reset()
	sel := selector.ParseDefault(pf.f.peer.addrString)
	for _, pathID := range []uint32{1, 2} {
		output, err := pf.f.api.AnnounceNLRIBatchResult(ctx, sel, pathRailBatch(pathRailINET("10.10.0.0/24", pathID, true)), plugin.OperatorSender())
		require.NoError(t, err)
		assert.Equal(t, uint32(1), output.Announced, "path %d is counted as announced", pathID)
	}
	assert.Empty(t, pf.offered(), "no Path Identifier route enters intake toward an ADD-PATH send peer")
	bodies := updateBodies(t, pf.f.conn.written())
	require.Len(t, bodies, 2, "one UPDATE per path")
	for i, pathID := range []byte{1, 2} {
		_, routes := pathRailFields(t, bodies[i])
		// RFC 7911 Section 3: the 4-octet Path Identifier precedes the prefix.
		assert.Equal(t, []byte{0, 0, 0, pathID, 24, 10, 10, 0}, routes, "UPDATE %d carries path %d", i, pathID)
	}
}

// VALIDATES: the withdrawal of an NLRI with an explicit Path Identifier toward
// an ADD-PATH send peer takes the direct rail its announcement took, and
// withdraws exactly that path from the peer, without an intake offer.
// PREVENTS: a withdrawal offered to intake, which holds nothing for the path,
// leaving the direct rail's announcement on the peer.
func TestOriginPathRailWithdrawalFollowsAnnouncementRail(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	pf := newPathRailFixture(t, ctx, "path-rail-withdraw-provider", capability.AddPathBoth)
	sel := selector.ParseDefault(pf.f.peer.addrString)
	route := pathRailBatch(pathRailINET("10.10.0.0/24", 1, true))
	_, err := pf.f.api.AnnounceNLRIBatchResult(ctx, sel, route, plugin.OperatorSender())
	require.NoError(t, err)
	require.Len(t, updateBodies(t, pf.f.conn.written()), 1, "the announcement reached the peer on the direct rail")

	pf.f.conn.reset()
	output, err := pf.f.api.WithdrawNLRIBatchResult(ctx, sel, route, plugin.OperatorSender())
	require.NoError(t, err)
	assert.Equal(t, uint32(1), output.Withdrawn)
	assert.Empty(t, pf.offered(), "neither the announcement nor its withdrawal enters intake")
	bodies := updateBodies(t, pf.f.conn.written())
	require.Len(t, bodies, 1, "one withdrawal UPDATE")
	withdrawn, routes := pathRailFields(t, bodies[0])
	assert.Equal(t, []byte{0, 0, 0, 1, 24, 10, 10, 0}, withdrawn, "the withdrawal names path 1 of the prefix")
	assert.Empty(t, routes)
}
