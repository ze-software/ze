// Design: docs/architecture/plugin/rib-storage-design.md -- received routes and wire consumers.
// Related: rfc9687_rib_release_test.go -- running reactor and RIB plugin fixture.
package reactor

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/adj_rib_in"
	bgprib "github.com/ze-software/ze/internal/component/bgp/plugins/rib"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rr"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rs"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// lowLivePeer owns one remote connection and its bounded wire capture. Cleanup
// MUST close the connection and join the reader before releasing the fixture.
type lowLivePeer struct {
	peer    *Peer
	remote  net.Conn
	mu      sync.Mutex
	frames  [][]byte
	dropped int // frames past lowLiveFramesMax, which were not retained
	stopped chan struct{}
}

// lowLiveFramesMax bounds the frames one remote peer retains. A route-server
// recovery under a small read pool writes one UPDATE per owed key, so a
// 2000-key scenario sends thousands of frames; a frame past the bound is
// counted in dropped, and the test fails rather than judging a truncated
// history: at once in ownershipLiveRead, at cleanup for every other reader
// (startCapture).
const lowLiveFramesMax = 16384

func lowLiveSettings(address string, local, remote uint32) *PeerSettings {
	s := NewPeerSettings(netip.MustParseAddr(address), local, remote, 0x0a0000fe)
	s.Connection = ConnectionPassive
	s.ReceiveHoldTime = 90 * time.Second
	s.ExportPolicy = setExportNextHopUnchanged(s.ExportPolicy)
	s.Capabilities = []capability.Capability{
		&capability.ASN4{ASN: local},
		&capability.Multiprotocol{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast},
	}
	return s
}

// installLiveNextHop supplies the interior host route ordinary selection needs
// to advertise a received IPv4 route (RFC 4271 Section 9.1.2).
func installLiveNextHop(t *testing.T, address netip.Addr) {
	t.Helper()
	loc := locrib.Default()
	if loc == nil {
		t.Fatal("the live router has no Loc-RIB")
	}
	t.Cleanup(redistevents.PreserveForTest())
	protocol := redistevents.RegisterProtocol("live-next-hop-test")
	prefix := netip.PrefixFrom(address, 32)
	loc.Insert(family.IPv4Unicast, prefix, locrib.Path{Source: protocol, Metric: 1})
	t.Cleanup(func() { loc.Remove(family.IPv4Unicast, prefix, protocol, 0) })
	if !igpcost.Resolve(loc, address).Resolved {
		t.Fatalf("the live Loc-RIB cannot resolve NEXT_HOP %s", address)
	}
}

// lowLiveRouter uses the same server ownership and registered plugins as the
// daemon. Routes enter only over the remote socket, never through a RIB setter.
func lowLiveRouter(t *testing.T, settings ...*PeerSettings) []*lowLivePeer {
	t.Helper()
	if ribevents.ValidationEnabled() {
		t.Fatal("live router fixture requires an absent validation owner")
	}
	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	needsRR := false
	for _, s := range settings {
		if s.RouteReflectorClient {
			needsRR = true
		}
	}
	for _, s := range settings {
		// This fixture declares the selecting RIB's bus grant explicitly.
		// Preserve any bus block the individual scenario already supplied.
		lowLiveAttachProcess(t, s, "bgp-rib", "update state refresh")
		// This fixture runs the route server's forward and replay rails. Its
		// complete explicit role takes precedence over ordinary RIB output.
		lowLiveAttachProcess(t, s, "bgp-rs", "update-received state open-received")
		if needsRR {
			lowLiveAttachProcess(t, s, "bgp-rr", "update-received state open-received")
		}
		lowLiveAttachProcess(t, s, "bgp-adj-rib-in", "update-received state")
		if err := r.AddPeer(s); err != nil {
			t.Fatal(err)
		}
	}
	pluginNames := []string{"bgp-rib", "bgp-adj-rib-in", "bgp-rs"}
	if needsRR {
		pluginNames = append(pluginNames, "bgp-rr")
	}
	srv := newBorrowedPluginServer(t, r, pluginNames...)
	// Stop clears the manager's process map. Keep the actual engine handles so
	// a fatal shutdown during the test cannot hide an unfinished owner release.
	processes := srv.ProcessManager().AllProcesses()
	r.SetPluginServer(srv)
	if err := r.StartWithContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stopAndWait(t, r)
		srv.Stop()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, proc := range processes {
			if err := proc.WaitEngine(ctx); err != nil {
				t.Errorf("live router plugin engine did not finish cleanup: %v", err)
				return
			}
			if err := proc.Wait(ctx); err != nil {
				t.Errorf("live router plugin workers did not finish cleanup: %v", err)
				return
			}
		}
		if err := srv.Wait(ctx); err != nil {
			t.Errorf("live router server handlers did not finish cleanup: %v", err)
			return
		}
		// A production daemon retains a refusing gate through shutdown. This
		// serial fixture owns the absent baseline of the next fictional daemon;
		// restore it only after every owner that could publish has returned.
		ribevents.RegisterValidationLookup(nil, nil)
	})
	startBorrowedPeers(t, r, srv)
	out := make([]*lowLivePeer, 0, len(settings))
	for _, s := range settings {
		p := r.peers[s.PeerKey()]
		lowEventually(t, func() bool { return p.currentSession() != nil && p.SessionState() == fsm.StateActive }, "peer active")
		server, remote := net.Pipe()
		v := &lowLivePeer{peer: p, remote: remote, stopped: make(chan struct{})}
		v.startCapture(t)
		t.Cleanup(func() {
			// MUST close before joining: the reader may be waiting for a header.
			_ = remote.Close()
			_ = server.Close()
			<-v.stopped
		})
		if err := p.acceptConnection(server); err != nil {
			t.Fatal(err)
		}
		open := &message.Open{Version: 4, MyAS: uint16(s.PeerAS), HoldTime: 90, BGPIdentifier: 0x0a000001 + uint32(len(out)),
			OptionalParams: []byte{2, 6, 65, 4, 0, 0, byte(s.PeerAS >> 8), byte(s.PeerAS), 2, 6, 1, 4, 0, 1, 0, 1}}
		v.send(t, message.PackTo(open, nil))
		lowEventually(t, func() bool { return p.SessionState() == fsm.StateOpenConfirm }, "OPEN accepted")
		v.send(t, message.PackTo(message.NewKeepalive(), nil))
		lowEventually(t, func() bool { return p.State() == PeerStateEstablished && !p.pendingSync() }, "peer initial sync")
		out = append(out, v)
	}
	return out
}

// startCapture starts readFrames and registers the check that fails t when a
// frame went past lowLiveFramesMax. Every reader of frames then judges a
// complete TCP history or the test fails, whichever reader it used, so the
// bound is never a silent truncation. The check is registered before the
// caller's cleanup that closes remote and joins stopped, so it runs after it.
func (p *lowLivePeer) startCapture(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.dropped != 0 {
			t.Errorf("peer %s sent %d frames past the %d retained: the test judged an incomplete TCP history",
				p.peer.Settings().Address, p.dropped, lowLiveFramesMax)
		}
	})
	go p.readFrames()
}

// readFrames runs once per remote peer, started by startCapture. Its owner
// MUST close remote and join stopped; at most lowLiveFramesMax frames are
// retained, and the rest are counted in dropped.
func (p *lowLivePeer) readFrames() {
	defer close(p.stopped)
	for {
		frame, err := core4271ReadMessage(p.remote)
		if err != nil {
			return
		}
		p.mu.Lock()
		if len(p.frames) < lowLiveFramesMax {
			p.frames = append(p.frames, frame)
		} else {
			p.dropped++
		}
		p.mu.Unlock()
	}
}

func (p *lowLivePeer) send(t *testing.T, frame []byte) {
	t.Helper()
	if err := p.remote.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.remote.Write(frame); err != nil {
		t.Fatal(err)
	}
}

// lowEventually polls ready until it answers true, and fails the test after
// five seconds.
//
// The pause between two polls is at least as long as the last poll took, so
// the poller never holds more than half of one CPU. A predicate such as
// ownershipLiveRead decodes the recipient's whole TCP history and, under
// -race, takes longer than a millisecond: a fixed 1 ms ticker then polled
// back to back. With GOMAXPROCS=1, or on a loaded CI runner, that loop
// starved the reactor goroutines whose output it was waiting for, and the
// condition stayed false until the deadline.
func lowEventually(t *testing.T, ready func() bool, what string) {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		start := time.Now()
		if ready() {
			return
		}
		pause := time.NewTimer(max(time.Millisecond, time.Since(start)))
		select {
		case <-pause.C:
		case <-deadline.C:
			pause.Stop()
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func (p *lowLivePeer) announcement(prefix []byte) []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, frame := range p.frames {
		if frame[18] != 2 {
			continue
		}
		u, err := message.UnpackUpdate(frame[19:])
		if err != nil {
			continue
		}
		if bytes.Equal(u.NLRI, prefix) {
			return bytes.Clone(u.PathAttributes)
		}
	}
	return nil
}

func lowInstalledAttributes(prefix []byte) []byte {
	var attrs []byte
	bgprib.RIBDumpBridge.DumpRIB(registry.RIBDumpVisitor{
		OnPeer: func(address string, _ uint32, _ [4]byte, _ bool) uint16 {
			if address == "192.0.2.1" {
				return 1
			}
			return 0
		},
		OnRoute: func(index, afi, safi uint16, bits uint8, nlri, attributes []byte) {
			if index == 1 && afi == 1 && safi == 1 && bits == prefix[0] && bytes.Equal(nlri, prefix[1:]) {
				attrs = bytes.Clone(attributes)
			}
		},
	})
	return attrs
}

func lowAssertAttribute(t *testing.T, attrs []byte, code attribute.AttributeCode, want []byte) {
	t.Helper()
	_, _, value, found := attribute.AttrFind(attrs, code)
	if !found || !bytes.Equal(value, want) {
		t.Fatalf("attribute %d = %x present=%v, want %x", code, value, found, want)
	}
}

// TestRFC7705NoPrependInstalledAndAdvertised inspects the running RIB and the
// internal neighbor after real ingress, including a path that already contains
// the legacy ASN: no-prepend must not strip a received occurrence either.
// RFC 7705 Section 3.3: "it MUST NOT append the \"Local AS\" ASN value in the AS_PATH attribute when installing the route or advertising that UPDATE to iBGP neighbors".
// RFC requirement: RFC7705-3.3-2 positive -- a no-prepend external source's exact AS_PATH is installed in the live RIB and sent to an internal neighbor without adding the legacy ASN.
// RFC requirement: RFC7705-3.3-2 negative -- an existing received legacy ASN remains exactly once in the installed and transmitted path; no-prepend neither inserts a duplicate nor strips the peer's path.
func TestRFC7705NoPrependInstalledAndAdvertised(t *testing.T) {
	source := acceptingLiveSettings(t, "192.0.2.1", 65010, 65002)
	source.GlobalLocalAS = 65000
	source.LocalASNoPrepend = true
	source.LoopAllowOwnAS = 1
	dest := acceptingLiveSettings(t, "192.0.2.2", 65000, 65000)
	peers := lowLiveRouter(t, source, dest)
	installLiveNextHop(t, source.Address)
	for i, path := range [][]byte{{2, 1, 0, 0, 0xfd, 0xea}, {2, 2, 0, 0, 0xfd, 0xea, 0, 0, 0xfd, 0xf2}} {
		prefix := []byte{24, 203, 0, byte(113 + i)}
		attrs := []byte{0x40, 1, 1, 0, 0x40, 2, byte(len(path))}
		attrs = append(attrs, path...)
		attrs = append(attrs, 0x40, 3, 4, 192, 0, 2, 1)
		peers[0].send(t, message.PackTo(&message.Update{PathAttributes: attrs, NLRI: prefix}, nil))
		lowEventually(t, func() bool { return lowInstalledAttributes(prefix) != nil }, "installed received route")
		lowAssertAttribute(t, lowInstalledAttributes(prefix), attribute.AttrASPath, path)
		lowEventually(t, func() bool { return peers[1].announcement(prefix) != nil }, "internal advertisement")
		lowAssertAttribute(t, peers[1].announcement(prefix), attribute.AttrASPath, path)
	}
}

// TestRFC7705MigrationWireSemantics compares native iBGP with both migration
// identities. The received route has a third-party first AS and LOCAL_PREF 231,
// so first-AS eBGP checks or external attribute discard cannot pass silently.
// RFC 7705 Section 4.2: "In each case, the BGP speaker MUST treat UPDATEs sent and received to this peer as if this was a natively configured iBGP session, as defined by [RFC4271] and [RFC4456]."
// RFC requirement: RFC7705-4.2-4 positive -- native and migrating sessions accept and install third-party AS_PATH and LOCAL_PREF unchanged; reflection sends those attributes with ORIGINATOR_ID and CLUSTER_LIST and no eBGP prepend.
// RFC requirement: RFC7705-4.2-4 negative -- both migration identities obey iBGP split horizon: a route from a non-client is not reflected to another non-client, while a reflector client receives the route with RFC4456 attributes.
func TestRFC7705MigrationWireSemantics(t *testing.T) {
	for _, tc := range []struct {
		name              string
		remote, migration uint32
	}{
		{"native", 65000, 0}, {"migration-retained", 65000, 65010}, {"migration-legacy", 65010, 65010},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := lowLiveSettings("192.0.2.1", 65000, tc.remote)
			source.MigrationAS = tc.migration
			dest := lowLiveSettings("192.0.2.2", 65000, tc.remote)
			dest.MigrationAS = tc.migration
			dest.RouteReflectorClient = true
			peers := lowLiveRouter(t, source, dest)
			path := []byte{2, 1, 0, 0, 0xfc, 0x00}
			attrs := []byte{0x40, 1, 1, 0, 0x40, 2, 6}
			attrs = append(attrs, path...)
			attrs = append(attrs, 0x40, 3, 4, 198, 51, 100, 1, 0x40, 5, 4, 0, 0, 0, 231)
			prefix := []byte{24, 203, 0, 113}
			peers[0].send(t, message.PackTo(&message.Update{PathAttributes: attrs, NLRI: prefix}, nil))
			lowEventually(t, func() bool { return lowInstalledAttributes(prefix) != nil }, "migration receive installation")
			lowAssertAttribute(t, lowInstalledAttributes(prefix), attribute.AttrASPath, path)
			lowAssertAttribute(t, lowInstalledAttributes(prefix), attribute.AttrLocalPref, []byte{0, 0, 0, 231})
			lowEventually(t, func() bool { return peers[1].announcement(prefix) != nil }, "migration reflected UPDATE")
			got := peers[1].announcement(prefix)
			lowAssertAttribute(t, got, attribute.AttrASPath, path)
			lowAssertAttribute(t, got, attribute.AttrLocalPref, []byte{0, 0, 0, 231})
			lowAssertAttribute(t, got, attribute.AttrOriginatorID, []byte{10, 0, 0, 1})
			cluster := make([]byte, 4)
			binary.BigEndian.PutUint32(cluster, dest.RouterID)
			lowAssertAttribute(t, got, attribute.AttrClusterList, cluster)
			// RFC 7705 Section 4.2 / RFC 4456 Section 9: the same route
			// must not cross the non-client-to-non-client boundary.
			f := newAIGPReplayFixture(t, nil)
			for _, p := range []*Peer{f.source, f.destination} {
				p.settings.LocalAS, p.settings.PeerAS = 65000, tc.remote
				p.settings.MigrationAS = tc.migration
				p.settings.ExportPolicy = setExportNextHopUnchanged(p.settings.ExportPolicy)
				p.refreshForwardFacts()
			}
			id := f.receive(t, buildUpdatePayload(attrs, prefix))
			update, present := f.r.recentUpdates.Get(id)
			if !present {
				t.Fatal("received route not cached")
			}
			if err := (&reactorAPIAdapter{r: f.r}).forwardUpdateCore(
				update, id, []*Peer{f.destination},
				forwardSourceInfo{resolved: true, isIBGP: !f.source.forwardFacts().isEBGP, globalLocalAS: 65000, peer: f.source},
			); !errors.Is(err, errAllDestinationsSuppressed) {
				t.Fatalf("non-client internal route error = %v, want %v", err, errAllDestinationsSuppressed)
			}
			f.drain(t)
			if len(f.conn.written()) != 0 {
				t.Fatal("split horizon leaked an UPDATE")
			}
		})
	}
}
