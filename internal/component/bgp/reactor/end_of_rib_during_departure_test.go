// Design: docs/guide/graceful-restart.md -- the End-of-RIB purge while another source leaves.
// Related: rs_departure_reconnect_test.go -- the route-server departure and its held lookup.
// Related: rfc4724_purge_queued_update_test.go -- grPurgeConnect, the same purge behind a queued UPDATE.
// Related: llgr_forked_filter_test.go -- llgrEgressExport, and bgp-gr on a connection of its own.
// RFC 4724 Section 4.2 -- see standards/rfc/short/rfc4724.md.
package reactor

import (
	"bytes"
	"context"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestEndOfRIBDuringDeparture sends the End-of-RIB of a returned neighbor while Ze
// decides the departure of another one, with the real bgp-rs, bgp-rib and bgp-gr.
// The departure needs two election rounds, and bgp-gr starts its purge between them.
//
// Four waits can form a circle: the session's worker waits for bgp-gr at the
// End-of-RIB, the purge of bgp-gr waits for bgp-rs to settle the departure, the
// departure waits for its second round, and that round waits for the worker of every
// source.
//
// VALIDATES: AC-30: the departure completes, and the purge removes what the neighbor
// did not send again.
// PREVENTS: the two of them waiting for each other until the time limit of the purge.
func TestEndOfRIBDuringDeparture(t *testing.T) {
	t.Run("bgp-gr in the daemon", func(t *testing.T) { endOfRIBDuringDeparture(t, func(*PeerSettings) {}) })
	t.Run("bgp-gr on its own connection", func(t *testing.T) {
		grOnItsOwnConnection(t)
		endOfRIBDuringDeparture(t, llgrEgressExport(t))
	})
}

// endOfRIBDuringDeparture holds the first round inside bgp-rib's answer. It lets the
// round go when bgp-gr published the cleanup that opens its purge: the worker of the
// returned neighbor has then handed the End-of-RIB to bgp-gr, and bgp-gr is inside its
// handler, because bgp-rs cannot settle a departure whose first round is held.
//
// Every message that starts with "control:" reports a fixture that did not reach the
// question.
func endOfRIBDuringDeparture(t *testing.T, configureClient func(*PeerSettings)) {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	peers, srv := endOfRIBDepartureRouter(t, configureClient)
	source := grPurgeConnect(t, peers[0], 0x0a00f201)
	leaving := lowLiveConnect(t, peers[1], 0x0a00f202)
	client := lowLiveConnect(t, peers[2], 0x0a00f203)
	for _, peer := range peers {
		// A route sent before this fence is lowered can reach the client twice.
		lowEventually(t, func() bool { return !peer.initialUpdateOwed.Load() }, "the peer-up replay fence lowered")
	}
	attrsReturned := firstASAttrs(4, 65002, 65002)
	attrsLeaving := firstASAttrs(4, 65003)
	gone := netip.MustParsePrefix("10.32.0.0/24")
	kept := netip.MustParsePrefix("10.31.0.0/24")
	address := source.peer.Settings().Address.String()
	stored := func(want map[string]uint8) func() bool {
		return func() bool {
			levels := grDownStaleLevels(t, llgrWriterRoutes(t, srv, "received", address))
			if len(levels) != len(want) {
				return false
			}
			for prefix, level := range want {
				got, present := levels[prefix]
				if !present {
					return false
				}
				if got != level {
					return false
				}
			}
			return true
		}
	}

	// The neighbor restarts and sends one of its two routes again.
	ownershipLiveSend(t, source, nil, attrsReturned, kept, gone)
	ownershipLiveThrough(t, client, kept, attrsReturned)
	ownershipLiveThrough(t, client, gone, attrsReturned)
	lowEventually(t, stored(map[string]uint8{kept.String(): 0, gone.String(): 0}), "the first announcement stored fresh")
	ordinaryBoundaryDrain(t, source)
	lowLiveDepart(t, source)
	lowEventually(t, stored(map[string]uint8{kept.String(): 1, gone.String(): 1}), "the routes retained as stale after the loss")
	returned := grPurgeConnect(t, peers[0], 0x0a00f201)
	ownershipLiveSend(t, returned, nil, attrsReturned, kept)
	lowEventually(t, stored(map[string]uint8{kept.String(): 0, gone.String(): 1}), "one route sent again, and the other one still stale")

	// The other source owns more prefixes at the client than one round takes. kept sorts
	// last, so the second round decides it, and the returned neighbor still offers it.
	departing := make([]netip.Prefix, 0, recoveryLookupKeysMax+1)
	for i := range recoveryLookupKeysMax {
		departing = append(departing, netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(29 + i/256), byte(i % 256), 0}), 24))
	}
	departing = append(departing, kept)
	for start := 0; start < len(departing); start += 250 {
		ownershipLiveSend(t, leaving, nil, attrsLeaving, departing[start:min(start+250, len(departing))]...)
	}
	for _, prefix := range departing {
		ownershipLiveThrough(t, client, prefix, attrsLeaving)
	}
	ordinaryBoundaryDrain(t, leaving)
	ordinaryBoundaryDrain(t, returned)
	require.Zero(t, ownershipLiveRead(t, client).withdrawals[gone], "control: the client lost the stale route before the End-of-RIB")

	tap := &lookupSizes{destination: client.peer.Settings().Address, seen: make(map[string]struct{}), hold: make(chan struct{})}
	release := sync.OnceFunc(func() { close(tap.hold) })
	t.Cleanup(release)
	publishLookupTap(t, tap.after)
	lowLiveDepart(t, leaving)
	lowEventually(t, func() bool {
		requests, _, _ := tap.result()
		return requests == 1
	}, "the first round held in bgp-rib's answer")

	// Subscribed only now, so no cleanup of an earlier step can open the round.
	purging := make(chan struct{})
	opened := sync.OnceFunc(func() { close(purging) })
	t.Cleanup(srv.Subscribe(retention.Namespace, retention.CleanupEventType, func(any) { opened() }))
	returned.send(t, message.PackTo(&message.Update{}, nil)) // The End-of-RIB of IPv4 unicast.
	select {
	case <-purging:
	case <-time.After(4 * time.Second): // Below the 5 seconds that a forked bgp-gr has for the event.
		t.Fatal("control: bgp-gr never started the purge of the End-of-RIB")
	}
	_, held := ownershipLiveRead(t, client).routes[departing[0]]
	require.True(t, held, "control: the client lost a prefix of the departure while its first round was held")
	release()

	// RFC 4724 Section 4.2: "Once the End-of-RIB marker for an address family is
	// received from the peer, it MUST immediately remove any routes from the peer that
	// are still marked as stale for that address family."
	lowEventually(t, func() bool {
		view := ownershipLiveRead(t, client)
		for _, prefix := range departing[:recoveryLookupKeysMax] {
			if _, holds := view.routes[prefix]; holds {
				return false
			}
		}
		return bytes.Equal(view.routes[kept], attrsReturned)
	}, "the departure to complete: its second round waits for the worker of the returned neighbor")
	ownershipLiveDecided(t, client, gone)
	lowEventually(t, stored(map[string]uint8{kept.String(): 0}), "the stale route purged and the other one kept")

	gr := srv.ProcessManager().Get("bgp-gr")
	require.NotNil(t, gr)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	require.NoError(t, gr.DrainEventsApplied(ctx), "bgp-gr did not finish with the End-of-RIB")
	requests, _, _ := tap.result()
	require.GreaterOrEqual(t, requests, 2, "control: one round decided the whole departure")
	require.Zero(t, ownershipLiveRead(t, client).withdrawals[kept], "the client lost a prefix that the returned neighbor offers")
	require.Equal(t, PeerStateEstablished, returned.peer.State())
	require.Equal(t, PeerStateEstablished, client.peer.State())
	issues := report.Errors(0)
	for i := range issues {
		issue := &issues[i]
		require.NotEqual(t, "doctor-bgp-plugin-events-undelivered", issue.Code, "a delivery reached its time limit: %s", issue.Message)
		require.NotEqual(t, "doctor-bgp-gr-rib-command-failed", issue.Code, "the purge reached its time limit: %s", issue.Message)
	}
}

// endOfRIBDepartureRouter runs three route-server clients: a graceful neighbor, a
// source, and a client that configureClient completes. None of the peers it returns is
// connected.
func endOfRIBDepartureRouter(t *testing.T, configureClient func(*PeerSettings)) ([]*Peer, *pluginserver.Server) {
	t.Helper()
	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	settings := []*PeerSettings{
		acceptingLiveSettings(t, "192.0.2.241", 65000, 65002),
		acceptingLiveSettings(t, "192.0.2.242", 65000, 65003),
		acceptingLiveSettings(t, "192.0.2.243", 65000, 65004),
	}
	restart, err := capability.Parse([]byte{64, 6, 0, 120, 0, 1, 1, 0x80}) // 120 seconds, IPv4 unicast, forwarding kept.
	require.NoError(t, err)
	settings[0].Capabilities = append(settings[0].Capabilities, restart...)
	addTestPeerBusGrant(settings[0], testPeerEndpointGrant{Name: "bgp-gr", Receive: strings.Fields("open state eor")})
	configureClient(settings[2])
	for _, s := range settings {
		s.RSClient = true
		lowLiveAttachProcess(t, s, "bgp-rib", "update state refresh eor")
		lowLiveAttachProcess(t, s, "bgp-rs", "update-received state open-received")
		lowLiveAttachProcess(t, s, "bgp-adj-rib-in", "update-received state")
		require.NoError(t, r.AddPeer(s))
	}
	srv := flowForwardPluginServer(t, r,
		plugin.PluginConfig{Name: routepolicy.PluginName, Internal: true, Encoder: "json"},
		plugin.PluginConfig{Name: "bgp-gr", Internal: true, Encoder: "json"},
	)
	r.SetPluginServer(srv)
	require.NoError(t, r.StartWithContext(context.Background()))
	t.Cleanup(func() { stopAndWait(t, r) })
	startBorrowedPeers(t, r, srv)
	peers := make([]*Peer, 0, len(settings))
	for _, s := range settings {
		peers = append(peers, r.peers[s.PeerKey()])
	}
	t.Cleanup(func() {
		// Stop the restart timers before the plugins and sockets are released.
		for _, peer := range peers {
			r.notifyPeerClosed(peer, closeWithReason(rpc.ReasonPeerRemoved))
		}
	})
	return peers, srv
}
