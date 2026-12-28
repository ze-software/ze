// Design: docs/architecture/bgp/structural-forwarding.md -- the fast path stays inside the source's network instance
// Related: delivery_graph.go -- deliveryPeerPathForSettings, the one reader that names the instance
// Related: forward_rs.go -- reactorForwardRSSectionResult destination selection
// Related: instance.go -- fwdKeyForSettings, one forward worker per peer of one instance

package reactor

import (
	"bytes"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
)

const (
	vrfRelayRed      = renewStaleInstance
	vrfRelayBlue     = "blue"
	vrfRelayEndpoint = "vrf-relay"
)

// vrfRelayPeerTree is one resolved peer as the parser receives it. A non-empty
// group makes it a member of that group.
func vrfRelayPeerTree(remote, group string) map[string]any {
	tree := map[string]any{
		"connection": map[string]any{
			"remote": map[string]any{"ip": remote},
			"local":  map[string]any{"ip": "192.0.2.1"},
		},
		"session": map[string]any{
			"asn": map[string]any{"local": "65000", "remote": "65001"},
		},
		"bus": map[string]any{
			"receive": map[string]any{"allow": []string{"bgp:update"}},
		},
	}
	if group != "" {
		tree["group-name"] = group
	}
	return tree
}

// vrfRelayReactor holds red, blue and the default instance, and one endpoint
// whose UPDATEs go to targets alone.
func vrfRelayReactor(t *testing.T, targets ...string) *Reactor {
	t.Helper()
	r := New(&Config{LocalAS: 65000, RouterID: 0xc0000201})
	require.NoError(t, r.ConfigureInstance(vrfRelayRed, 1001, vrfRelayRed, nil, &Config{LocalAS: 65000, RouterID: 0xc0000201}))
	require.NoError(t, r.ConfigureInstance(vrfRelayBlue, 1002, vrfRelayBlue, nil, &Config{LocalAS: 65000, RouterID: 0xc0000201}))
	endpoint := testBusEndpointAll(vrfRelayEndpoint)
	if len(targets) != 0 {
		block, err := plugin.ParseBusBlockFromMap(map[string]any{"send": map[string]any{"to": targets}}, "bus endpoint "+vrfRelayEndpoint)
		require.NoError(t, err)
		endpoint.OwnBlock = block
		endpoint.OwnOrigin = busgraph.BusOriginWritten
		endpoint.OwnSource = "bus endpoint " + vrfRelayEndpoint
	}
	r.testBusEndpoints = []busgraph.BusParticipantInput{endpoint}
	return r
}

// addParsedPeer sends one peer through the config parser and adds it to instance.
func addParsedPeer(t *testing.T, r *Reactor, instance, name, remote, group string) *PeerSettings {
	t.Helper()
	peers, err := PeersFromTree(map[string]any{"peer": map[string]any{name: vrfRelayPeerTree(remote, group)}})
	require.NoError(t, err)
	require.Len(t, peers, 1)
	require.NoError(t, r.AddPeerInInstance(instance, peers[0]))
	return peers[0]
}

func publishVRFRelayGraph(t *testing.T, r *Reactor) *busgraph.DeliveryGraph {
	t.Helper()
	r.mu.Lock()
	r.publishDeliveryGraphLocked()
	r.mu.Unlock()
	graph := r.DeliveryGraph()
	require.NotNil(t, graph)
	return graph
}

// VALIDATES: a peer that went through the parser is published under the path of
// its network instance, group members with their parent group, and a grant that
// names that path admits the endpoint to that peer alone.
// PREVENTS: a VRF peer published as /bgp/peer/<name>, which no VRF grant
// reaches and a default-instance grant does.
func TestParsedPeerIsPublishedInItsInstance(t *testing.T) {
	const redPath = "/network/instance/red/bgp/peer/edge"
	const redMember = "/network/instance/red/bgp/group/ix/peer/member"
	r := vrfRelayReactor(t, redPath, redMember)
	edge := addParsedPeer(t, r, vrfRelayRed, "edge", "192.0.2.2", "")
	member := addParsedPeer(t, r, vrfRelayRed, "member", "192.0.2.3", "ix")
	addParsedPeer(t, r, "", "edge", "192.0.2.4", "")
	graph := publishVRFRelayGraph(t, r)

	require.Equal(t, redPath, graph.ParticipantPathForAddrInInstance(vrfRelayRed, "192.0.2.2"))
	require.Equal(t, redMember, graph.ParticipantPathForAddrInInstance(vrfRelayRed, "192.0.2.3"))
	require.True(t, graph.MaySendInInstance(vrfRelayRed, "192.0.2.2", vrfRelayEndpoint, bgpevents.SendUpdate))
	require.True(t, graph.MaySendInInstance(vrfRelayRed, "192.0.2.3", vrfRelayEndpoint, bgpevents.SendUpdate))
	require.False(t, graph.MaySendInInstance("", "192.0.2.4", vrfRelayEndpoint, bgpevents.SendUpdate),
		"the grant names red's peer, not the default peer of the same name")

	node := deliveryPeerFromSettings(member)
	require.Equal(t, "/network/instance/red/bgp/group/ix", node.ParentPath)
	require.Equal(t, redMember+" > bus", node.BusSource, "the location an operator reads names the instance")
	require.Equal(t, redPath+" > bus", deliveryPeerFromSettings(edge).BusSource)
}

// VALIDATES: peers of one name in red, blue and the default instance are three
// participants, and a grant to the default one reaches no VRF peer.
// PREVENTS: the graph keeping the first of three equal paths and dropping the
// other two, or a default-instance grant reaching a VRF peer of that name.
func TestSameNamedPeersStayApartAcrossInstances(t *testing.T) {
	r := vrfRelayReactor(t, "/bgp/peer/edge")
	addParsedPeer(t, r, vrfRelayRed, "edge", "192.0.2.2", "")
	addParsedPeer(t, r, vrfRelayBlue, "edge", "192.0.2.2", "")
	addParsedPeer(t, r, "", "edge", "192.0.2.2", "")
	graph := publishVRFRelayGraph(t, r)

	for instance, want := range map[string]string{
		vrfRelayRed:  "/network/instance/red/bgp/peer/edge",
		vrfRelayBlue: "/network/instance/blue/bgp/peer/edge",
		"":           "/bgp/peer/edge",
	} {
		require.Equal(t, want, graph.ParticipantPathForAddrInInstance(instance, "192.0.2.2"), "instance %q", instance)
		require.Equal(t, instance == "", graph.MaySendInInstance(instance, "192.0.2.2", vrfRelayEndpoint, bgpevents.SendUpdate),
			"a grant to the default peer, instance %q", instance)
	}
}

// VALIDATES: a dynamic group's template and its member are published under
// their instance, each prefixed once, and unchanged in the default instance.
// PREVENTS: a member published in the default form, or a path that names the
// instance twice.
func TestDynamicGroupIsPublishedInItsInstance(t *testing.T) {
	for instance, prefix := range map[string]string{vrfRelayRed: "/network/instance/red", "": ""} {
		t.Run("instance "+instance, func(t *testing.T) {
			template, err := ParseDynamicGroupTemplate("ix", map[string]any{
				"connection": map[string]any{"local": map[string]any{"ip": "192.0.2.1"}},
				"session":    map[string]any{"asn": map[string]any{"local": "65000"}},
			}, 65000, 0xc0000201)
			require.NoError(t, err)
			template.NetworkInstance = instance
			group := &DynamicGroupConfig{
				GroupName: "ix",
				Ranges:    []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")},
				Settings:  template,
			}
			node, ok := dynamicGroupDeliveryPeer(group, true)
			require.True(t, ok)
			require.Equal(t, prefix+"/bgp/group/ix", node.Path)

			memberPath := prefix + "/bgp/group/ix/peer/dyn-198.51.100.7"
			r := vrfRelayReactor(t, memberPath)
			r.mu.Lock()
			r.setDynamicGroupsLocked(instance, []*DynamicGroupConfig{group})
			member, err := r.createDynamicPeerInInstance(instance, group, netip.MustParseAddr("198.51.100.7"))
			r.mu.Unlock()
			require.NoError(t, err)
			graph := publishVRFRelayGraph(t, r)
			require.Equal(t, memberPath, graph.ParticipantPathForAddrInInstance(instance, "198.51.100.7"))
			require.True(t, graph.MaySendInInstance(instance, "198.51.100.7", vrfRelayEndpoint, bgpevents.SendUpdate))
			require.Equal(t, prefix+"/bgp/group/ix", deliveryPeerParentPathForSettings(member.Settings()))
		})
	}
}

// VALIDATES: the instance is applied when the path is read: the stored path
// stays relative, so settings copied to another instance name that one, and a
// path that already names an instance is left alone.
// PREVENTS: a prefix stored for one instance and read in another.
func TestBusPathFollowsTheInstanceOfTheSettings(t *testing.T) {
	peers, err := PeersFromTree(map[string]any{"peer": map[string]any{"edge": vrfRelayPeerTree("192.0.2.2", "")}})
	require.NoError(t, err)
	require.Len(t, peers, 1)
	settings := *peers[0]
	for _, tc := range []struct{ instance, want string }{
		{"", "/bgp/peer/edge"},
		{vrfRelayRed, "/network/instance/red/bgp/peer/edge"},
		{vrfRelayBlue, "/network/instance/blue/bgp/peer/edge"},
		{"default", "/bgp/peer/edge"},
	} {
		settings.NetworkInstance = tc.instance
		require.Equal(t, tc.want, settings.BusParticipantPath(), "instance %q", tc.instance)
		require.Equal(t, "/bgp/peer/edge", settings.BusPath, "the stored path is relative to its block")
		require.Equal(t, tc.want, busgraph.InstanceBusPath(tc.instance, tc.want), "applied twice")
	}
}

// VALIDATES: a published peer carries the grants of the peer created at its
// address in its own instance.
// PREVENTS: a VRF peer taking the grants of a default-instance peer created at
// the same address, and a peer created in a VRF losing its own.
func TestCreatedPeerGrantsStayInTheirInstance(t *testing.T) {
	r := vrfRelayReactor(t)
	addr := netip.MustParseAddr("192.0.2.2")
	addParsedPeer(t, r, vrfRelayRed, "edge", "192.0.2.2", "")
	addParsedPeer(t, r, vrfRelayBlue, "edge", "192.0.2.2", "")
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, instance := range []string{"", vrfRelayBlue} {
		r.ensureCreatedPeersLocked(instance)[addr] = "edge"
		r.ensureCreatedPeerMetaLocked(instance)[addr] = createdPeerMeta{CreatedBy: "script-" + instance}
	}
	key := peerKeyFromAddrPort(addr, DefaultBGPPort)
	require.Empty(t, r.publishedDeliveryPeerLocked(r.peerMapLocked(vrfRelayRed)[key]).CreatedBy)
	require.Equal(t, "script-blue", r.publishedDeliveryPeerLocked(r.peerMapLocked(vrfRelayBlue)[key]).CreatedBy)
}

// vrfFanout is a source and one client in red, and three default-instance peers
// that would accept the route: one at the source's address, one at the
// client's, one at an address of its own.
type vrfFanout struct {
	h       *fanoutHarness
	r       *Reactor
	source  *Peer
	client  *Peer
	twin    *Peer // default-instance peer at the client's address
	outputs map[string]*bytes.Buffer
	flush   func()
}

func newVRFFanout(t *testing.T) *vrfFanout {
	t.Helper()
	h := newFanoutHarnessWith(t, 2, 1, fanoutOpts{groups: true})
	f := &vrfFanout{h: h, r: h.adapter.r, client: h.dests[0], outputs: make(map[string]*bytes.Buffer)}
	f.source = f.r.peers[netip.AddrPortFrom(h.update.SourcePeerIP, DefaultBGPPort)]
	require.NotNil(t, f.source)

	// The red source is an internal reflector client with a router id of its
	// own, so what the client receives tells whose facts were read.
	f.source.settings.PeerAS = f.source.settings.LocalAS
	f.source.resolvedPeerAS.Store(f.source.settings.PeerAS)
	f.source.settings.RouteReflectorClient = true
	f.source.remoteRouterID.Store(0x0a000001)
	moveToRenewInstance(t, f.r, f.source, f.client)

	ctx, ctxID := f.client.sendCtx.Load(), f.client.sendCtxID
	sourceTwin := makeRSPeer(t, h.update.SourcePeerIP.String(), 65077, ctx, ctxID)
	sourceTwin.remoteRouterID.Store(0x0a0000ff)
	f.twin = makeRSPeer(t, f.client.Settings().Address.String(), 65078, ctx, ctxID)
	f.r.mu.Lock()
	for _, peer := range []*Peer{sourceTwin, f.twin} {
		require.True(t, peer.forwardFacts().rsRelaySend, "the default peer would accept the route")
		peer.reactor = f.r
		f.r.peers[peer.Settings().PeerKey()] = peer
	}
	f.r.mu.Unlock()

	var sessions []*Session
	for name, peer := range map[string]*Peer{
		"client": f.client, "source twin": sourceTwin, "client twin": f.twin, "default peer": h.dests[1],
	} {
		f.outputs[name] = &bytes.Buffer{}
		sessions = append(sessions, rsSelectionWriter(t, peer, f.outputs[name]))
	}
	f.flush = func() {
		for _, session := range sessions {
			require.NoError(t, session.bufWriter.Flush())
		}
	}
	fixtureForwardOrigin(t, h.update, f.source, f.source.testInitialSync())
	return f
}

// requireClientAlone checks the bytes on every session: the red client holds
// the route, reflected with the red source's identity, and nobody else holds
// anything.
func (f *vrfFanout) requireClientAlone(t *testing.T) {
	t.Helper()
	f.flush()
	for name, output := range f.outputs {
		if name != "client" {
			require.Zero(t, output.Len(), "%s received %x", name, output.Bytes())
		}
	}
	sent := f.outputs["client"].Bytes()
	require.Greater(t, len(sent), message.HeaderLen, "the red client received no UPDATE")
	body, err := message.UnpackUpdate(sent[message.HeaderLen:])
	require.NoError(t, err)
	require.Equal(t, []byte{24, 10, 0, 0, 24, 10, 0, 1}, body.NLRI)
	_, _, originator, found := attribute.AttrFind(body.PathAttributes, attribute.AttrOriginatorID)
	require.True(t, found, "the red source is a reflector client, so its route is reflected")
	require.Equal(t, []byte{10, 0, 0, 1}, originator, "the originator is the red source, not the default peer at its address")
}

// VALIDATES: the fast path sends the route of a source in a VRF to that VRF's
// peers alone, on the first pass and on the per-section redo, and reads the
// source's reflection facts from that VRF.
// PREVENTS: the route leaking to default-instance peers, the VRF's own clients
// receiving nothing, and the facts of a default peer at the source's address
// standing in for the source's.
func TestRSFastPathStaysInTheSourceInstance(t *testing.T) {
	t.Run("first pass", func(t *testing.T) {
		f := newVRFFanout(t)
		skipped, dispatched := reactorForwardRS(f.r, f.h.update, 1, f.h.update.SourcePeerIP, f.source)
		require.Empty(t, skipped)
		require.Equal(t, 1, dispatched)
		f.requireClientAlone(t)
	})
	t.Run("redo", func(t *testing.T) {
		f := newVRFFanout(t)
		skipped, dispatched, retry := reactorForwardRSSection(f.r, f.h.update, f.h.update.WireUpdate,
			[]*Peer{f.client, f.twin}, 1, f.h.update.SourcePeerIP, f.source)
		require.Empty(t, skipped)
		require.Empty(t, retry)
		require.Equal(t, 1, dispatched)
		f.requireClientAlone(t)
	})
}

// VALIDATES: a source in the default instance still reaches its own peers, and
// no peer of a VRF.
// PREVENTS: the instance bound changing what a router with no VRF sends.
func TestRSFastPathDefaultSourceKeepsItsPeers(t *testing.T) {
	h := newFanoutHarnessWith(t, 2, 1, fanoutOpts{groups: true})
	r := h.adapter.r
	source := r.peers[netip.AddrPortFrom(h.update.SourcePeerIP, DefaultBGPPort)]
	require.NotNil(t, source)
	moveToRenewInstance(t, r, h.dests[0])
	h.dests[1].refreshForwardFacts()
	var red, own bytes.Buffer
	redSession := rsSelectionWriter(t, h.dests[0], &red)
	ownSession := rsSelectionWriter(t, h.dests[1], &own)
	fixtureForwardOrigin(t, h.update, source, source.testInitialSync())

	skipped, dispatched := reactorForwardRS(r, h.update, 1, h.update.SourcePeerIP, source)
	require.Empty(t, skipped)
	require.Equal(t, 1, dispatched)
	require.NoError(t, redSession.bufWriter.Flush())
	require.NoError(t, ownSession.bufWriter.Flush())
	require.Greater(t, own.Len(), message.HeaderLen, "the default peer received no UPDATE")
	require.Zero(t, red.Len(), "the red peer received %x", red.Bytes())
}

// VALIDATES: two peers at one address in two instances have a forward worker
// each. Peer.fwdKey, the key of the peer's forward facts and handOffForwardFlush
// name the same one, the one the peer's outgoing pool is registered under.
// PREVENTS: one worker taking both peers' items, which writes the whole batch
// to the peer of the first item, in the wrong instance.
func TestForwardWorkerBelongsToOneInstance(t *testing.T) {
	f := newVRFFanout(t)
	type handled struct {
		key  fwdKey
		peer *Peer
	}
	seen := make(chan handled, 2)
	pool := newFwdPool(func(key fwdKey, items []fwdItem) {
		for i := range items {
			seen <- handled{key: key, peer: items[i].peer}
		}
	}, fwdPoolConfig{chanSize: 4, idleTimeout: time.Second})
	t.Cleanup(pool.Stop)
	f.r.fwdPool = pool

	peers := []*Peer{f.client, f.twin}
	require.Equal(t, f.client.Settings().PeerKey(), f.twin.Settings().PeerKey(), "the fixture needs one address twice")
	require.NotEqual(t, f.client.fwdKey(), f.twin.fwdKey())
	for _, peer := range peers {
		require.Equal(t, peer.fwdKey(), peer.forwardFacts().fwdKey())
		require.True(t, peer.handOffForwardFlush(peer.currentSession()))
	}
	for range peers {
		select {
		case got := <-seen:
			require.Equal(t, got.peer.fwdKey(), got.key)
		case <-time.After(5 * time.Second):
			t.Fatal("a forward worker did not run")
		}
	}
	pool.registerOutgoingPool(f.client.fwdKey(), message.MaxMsgLen)
	require.NotNil(t, pool.outgoingPool(f.client.forwardFacts().fwdKey()))
	require.Nil(t, pool.outgoingPool(f.twin.forwardFacts().fwdKey()))
}
