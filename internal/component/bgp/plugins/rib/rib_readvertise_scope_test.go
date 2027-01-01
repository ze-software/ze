// Design: docs/architecture/plugin/rib-storage-design.md -- request bgp rib source readvertise
// Related: rib_source_readvertise.go -- sentForSourceLocked, which picks the copies
// Related: rib_source_mutation.go -- sentBehindSourceLocked

package rib

import (
	"net/netip"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The command names resendConnection. The source had one connection before it, and
// has had one since.
const (
	resendEarlier = resendConnection - 1
	resendLater   = resendConnection + 1
)

// receivedPath is one route that the source delivered on connection as message. raw
// starts with the source's Path Identifier on an ADD-PATH session.
type receivedPath struct {
	raw                 []byte
	connection, message uint64
}

// clientCopy is one route that the client was sent under receipt. raw starts with
// the client's Path Identifier on an ADD-PATH session, and path is the identifier
// that the route had when Ze received it.
type clientCopy struct {
	raw                                  []byte
	source, connection, message, receipt uint64
	path                                 uint32
}

// storeReceivedPath stores path as a long-lived stale route of resendSource.
func storeReceivedPath(t *testing.T, r *RIBManager, fam family.Family, addPath bool, path receivedPath) {
	t.Helper()
	address := netip.MustParseAddr("192.0.2.69")
	receipt := 8000 + path.connection
	reference, err := r.sourceLeases.acquire(t.Context(), address, resendSource, receipt, path.connection)
	require.NoError(t, err)
	defer reference.Release()
	entry, fingerprint, size, err := storage.ParseRouteEntry(nativeSentAttrs())
	require.NoError(t, err)
	defer entry.Release()
	entry.MsgID = path.message
	entry.SourceReceipt = receipt
	entry.SetSourceReference(reference)
	r.peerMu.Lock()
	defer r.peerMu.Unlock()
	routes := r.bgpPeers[resendSource]
	if routes == nil {
		routes, err = storage.NewAddressPeerRIB(address)
		require.NoError(t, err)
		routes.SetAddPath(fam, addPath)
		r.bgpPeers[resendSource] = routes
	}
	require.NoError(t, routes.InsertEntry(fam, entry, fingerprint, size, path.raw))
	routes.ModifyFamilyAll(fam, func(stored *storage.RouteEntry) { stored.StaleLevel = storage.DepreferenceThreshold })
}

// recordClientCopy records the sent event of held at the client.
func recordClientCopy(t *testing.T, r *RIBManager, fam family.Family, addPath bool, held *clientCopy) {
	t.Helper()
	event := nativeSentEvent(t, netip.MustParseAddr("192.0.2.70"), resendClient, held.source, fam, held.raw, nativeSentAttrs(), addPath, false)
	event.MsgID = held.receipt
	event.RouteMeta[bgptypes.SourceConnectionMeta] = strconv.FormatUint(held.connection, 10)
	event.RouteMeta[bgptypes.ReplaySourceMessageMeta] = float64(held.message)
	if addPath {
		event.RouteMeta[bgptypes.SentPathSourcesMeta] = []wireu.SentPathSource{{Family: fam, PathID: held.path}}
	}
	r.handleSent(event)
}

// TestSourceReadvertiseSendsOnlyThatConnection resends the routes of one ended
// connection to a client that holds copies of several connections and sources.
//
// RFC 9494 Section 4.2: "Note that this requirement implies that the routes would
// need to be readvertised in order to disseminate the modified community."
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-28 (b): a copy that an earlier
// connection delivered is sent when the named connection holds a later version of the
// same path, for a client with and without ADD-PATH and for a FlowSpec rule. Each copy
// is offered once, as long-lived stale. A copy that the earlier connection still
// holds, one of a later connection, one whose path nobody holds and one of another
// source are not offered.
// PREVENTS: a client that keeps a long-lived stale route without its mark, and a path
// or a rule of another source sent again because it shares the prefix or the family.
func TestSourceReadvertiseSendsOnlyThatConnection(t *testing.T) {
	flow := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	const earlierMessage, namedMessage, laterMessage = uint64(9040), uint64(9041), uint64(9042)
	// rule matches the destination 192.0.<octet>.0/24. RFC 8955 Section 4.
	rule := func(octet byte) []byte { return []byte{5, 1, 24, 192, 0, octet} }
	for _, tt := range []struct {
		name     string
		family   family.Family
		addPath  bool
		received []receivedPath
		held     []clientCopy
		want     []string // The receipts that are offered.
	}{
		{
			name:   "copies behind the source",
			family: family.IPv4Unicast,
			received: []receivedPath{
				{raw: []byte{8, 10}, connection: resendConnection, message: namedMessage},
				{raw: []byte{8, 11}, connection: resendConnection, message: namedMessage},
				{raw: []byte{8, 12}, connection: resendEarlier, message: earlierMessage},
				{raw: []byte{8, 13}, connection: resendConnection, message: namedMessage},
				{raw: []byte{8, 15}, connection: resendConnection, message: namedMessage},
			},
			held: []clientCopy{
				{raw: []byte{8, 10}, source: resendSource, connection: resendEarlier, message: earlierMessage, receipt: 1701}, // Behind.
				{raw: []byte{8, 11}, source: resendSource, connection: resendConnection, message: namedMessage, receipt: 1702},
				{raw: []byte{8, 12}, source: resendSource, connection: resendEarlier, message: earlierMessage, receipt: 1703}, // The earlier connection holds it.
				{raw: []byte{8, 13}, source: resendSource, connection: resendLater, message: laterMessage, receipt: 1704},     // A newer version.
				{raw: []byte{8, 14}, source: resendSource, connection: resendEarlier, message: earlierMessage, receipt: 1705}, // Nobody holds it.
				{raw: []byte{8, 15}, source: resendOther, connection: resendEarlier, message: earlierMessage, receipt: 1706},
			},
			want: []string{"1701", "1702"},
		},
		{
			// Every path has the same prefix.
			name:    "ADD-PATH",
			family:  family.IPv4Unicast,
			addPath: true,
			received: []receivedPath{
				{raw: []byte{0, 0, 0, 7, 8, 10}, connection: resendConnection, message: namedMessage},
				{raw: []byte{0, 0, 0, 8, 8, 10}, connection: resendConnection, message: namedMessage},
				{raw: []byte{0, 0, 0, 9, 8, 10}, connection: resendEarlier, message: earlierMessage},
			},
			held: []clientCopy{
				{raw: []byte{0, 0, 0, 101, 8, 10}, path: 7, source: resendSource, connection: resendConnection, message: namedMessage, receipt: 1801},
				{raw: []byte{0, 0, 0, 102, 8, 10}, path: 8, source: resendSource, connection: resendEarlier, message: earlierMessage, receipt: 1802}, // Behind.
				{raw: []byte{0, 0, 0, 103, 8, 10}, path: 9, source: resendSource, connection: resendEarlier, message: earlierMessage, receipt: 1803}, // The earlier connection holds it.
				{raw: []byte{0, 0, 0, 104, 8, 10}, path: 7, source: resendOther, connection: resendConnection, message: namedMessage, receipt: 1804},
			},
			want: []string{"1801", "1802"},
		},
		{
			name:   "FlowSpec",
			family: flow,
			received: []receivedPath{
				{raw: rule(1), connection: resendConnection, message: namedMessage},
				{raw: rule(2), connection: resendConnection, message: namedMessage},
				{raw: rule(3), connection: resendEarlier, message: earlierMessage},
				{raw: rule(4), connection: resendConnection, message: namedMessage},
			},
			held: []clientCopy{
				{raw: rule(1), source: resendSource, connection: resendConnection, message: namedMessage, receipt: 1901},
				{raw: rule(2), source: resendSource, connection: resendEarlier, message: earlierMessage, receipt: 1902}, // Behind.
				{raw: rule(3), source: resendSource, connection: resendEarlier, message: earlierMessage, receipt: 1903}, // The earlier connection holds it.
				{raw: rule(4), source: resendOther, connection: resendEarlier, message: earlierMessage, receipt: 1904},
			},
			want: []string{"1901", "1902"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			family.RegisterTestFamilies()
			r, _ := sourceLeaseTestRIB(t, true)
			t.Cleanup(r.ribOut.ReleaseAll)
			for _, path := range tt.received {
				storeReceivedPath(t, r, tt.family, tt.addPath, path)
			}
			r.peerMu.Lock()
			r.peerMeta[resendSource] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.69"), ConnectionID: resendConnection}
			r.peerUp[resendClient] = true
			r.peerMeta[resendClient] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.70"), refreshOwner: resendClient, refreshSession: 42}
			r.peerMu.Unlock()
			for i := range tt.held {
				recordClientCopy(t, r, tt.family, tt.addPath, &tt.held[i])
			}
			require.Equal(t, len(tt.held), r.ribOut.PeerLen(resendClient), "control: the client holds every copy")
			engine := newResendEngine(t, r, func(*resendOffer) resendAnswer { return resendAnswer{} })

			status, data, err := r.handleCommand(cmdRIBSourceReadvertise, "*",
				[]string{"owner", "701", "connection", "41", "family", tt.family.String()})
			require.NoError(t, err)
			require.Equal(t, statusDone, status)
			require.Equal(t, map[string]any{jsonKeyPeerOwner: "701", "connection-id": "41", "readvertised": len(tt.want)}, data)
			require.ElementsMatch(t, tt.want, engine.receipts())
			require.Empty(t, engine.markers, "the resend is no refresh")
			for i := range engine.offers {
				require.EqualValues(t, storage.DepreferenceThreshold, engine.offers[i].meta[bgptypes.ReplayStaleLevelMeta])
			}
		})
	}
}

// TestSourceReadvertiseStaysInItsInstance runs the command in a named network instance
// and in the default one. The source and the client have the same identity in both.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D23, "Whom it reaches": the command
// declares that it runs in an instance, and it reaches the clients of that instance
// alone. An instance with no RIB refuses it.
// PREVENTS: the stale routes of one VRF sent again to the clients of another, or never.
func TestSourceReadvertiseStaysInItsInstance(t *testing.T) {
	declared := false
	for _, decl := range sourceCommandDecls() {
		if decl.Name == cmdRIBSourceReadvertise {
			declared = decl.Instance
		}
	}
	require.True(t, declared, "the engine gives the instance only to a command that declares it")

	const named = "blue"
	rp := newRIBPlugin(t.Context(), nil, false)
	engines := make(map[string]*resendEngine)
	for instance, receipt := range map[string]uint64{"": 1701, named: 2701} {
		r := resendFixture(t)
		r.networkInstance = instance
		resendRow(t, r, resendClient, resendSource, resendConnection, "198.51.100.0/24", receipt)
		engines[instance] = newResendEngine(t, r, func(*resendOffer) resendAnswer { return resendAnswer{} })
		rp.ribs[instance] = r
	}
	run := func(instance string) (string, any, error) {
		return rp.handleExecuteCommand(sdk.CommandInstance{Name: instance}, "", cmdRIBSourceReadvertise,
			[]string{"owner", "701", "connection", "41", "family", "ipv4/unicast"}, "*", nil)
	}

	_, data, err := run(named)
	require.NoError(t, err)
	require.Equal(t, map[string]any{jsonKeyPeerOwner: "701", "connection-id": "41", "readvertised": 1}, data)
	require.Equal(t, []string{"2701"}, engines[named].receipts())
	require.Empty(t, engines[""].receipts(), "the default instance has the same client and source")

	status, _, err := run("green")
	require.Equal(t, statusError, status)
	require.ErrorContains(t, err, "green")
	require.Empty(t, engines[""].receipts(), "an unknown instance is not the default one")

	_, _, err = run("")
	require.NoError(t, err)
	require.Equal(t, []string{"1701"}, engines[""].receipts())
	require.Len(t, engines[named].receipts(), 1)
}
