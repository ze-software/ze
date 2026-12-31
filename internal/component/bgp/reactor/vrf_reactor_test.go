// Design: docs/architecture/bgp/README.md -- single multi-VRF BGP Reactor isolation, sockets, watches, metrics, and BFD client
// Design: docs/architecture/bgp/interface-event-reactions.md -- shared address watch per-instance fan-out and dormant peers
// Design: docs/architecture/bgp/protocol-event-capture.md -- per-instance capture file naming
// Design: docs/architecture/gtsm.md -- per-instance GTSM publisher slices

package reactor

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"net/netip"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/route"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/gtsm"
	"github.com/ze-software/ze/internal/component/plugin"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// vrfTestListener is an in-memory net.Listener that blocks Accept until Close,
// allowing unit tests to exercise vrffollow.ListenNowOrLater and Reactor
// listener maps without opening real host sockets.
type vrfTestListener struct {
	addr   net.Addr
	closed chan struct{}
	once   sync.Once
}

func newVRFTestListener(address string) *vrfTestListener {
	tcpAddr, err := net.ResolveTCPAddr("tcp", address)
	if err != nil {
		tcpAddr = &net.TCPAddr{IP: net.ParseIP("192.0.2.1"), Port: 179}
	}
	return &vrfTestListener{
		addr:   tcpAddr,
		closed: make(chan struct{}),
	}
}

func (l *vrfTestListener) Accept() (net.Conn, error) {
	<-l.closed
	return nil, net.ErrClosed
}

func (l *vrfTestListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *vrfTestListener) Addr() net.Addr {
	return l.addr
}

// vrfTestListenerFactory records every Listen call and returns an in-memory
// vrfTestListener.
type vrfTestListenerFactory struct {
	mu      sync.Mutex
	opened  []string
	refusal error
}

func (f *vrfTestListenerFactory) Listen(_ context.Context, _, address string) (net.Listener, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refusal != nil {
		return nil, f.refusal
	}
	f.opened = append(f.opened, address)
	return newVRFTestListener(address), nil
}

func (f *vrfTestListenerFactory) openCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.opened)
}

func newVRFTestPeerSettings(instance, name string, localAS, peerAS, routerID uint32) *PeerSettings {
	ps := NewPeerSettings(netip.MustParseAddr("192.0.2.2"), localAS, peerAS, routerID)
	ps.NetworkInstance = instance
	ps.Name = name
	ps.LocalAddress = netip.MustParseAddr("192.0.2.1")
	ps.Connection = ConnectionPassive
	return ps
}

// TestSingleReactorIsolatesOverlappingVRFs verifies that one multi-VRF Reactor
// isolates identical neighbor and local IPs across default, red, and blue:
// composite peer maps, RFC 6286 router-ID claims, AC-27 per-instance restart
// flags, per-instance GTSM publisher slices, AC-38 report-bus scoping, and
// AC-22 operator refusal/fix naming.
//
// VALIDATES: spec-vrf-4e-2 AC-1, AC-22, AC-26, AC-27, AC-38.
// PREVENTS: cross-VRF peer collisions, GTSM slice clobbering, shared restart
// windows, or default-only report/refusal strings for named instances.
func TestSingleReactorIsolatesOverlappingVRFs(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	r := New(&Config{
		Port:       179,
		RouterID:   0x01010101,
		LocalAS:    65000,
		Standalone: true,
	})
	t.Cleanup(func() {
		ribpolicy.PublishLocalOriginAS(networkinstance.DefaultTableID, 0)
		ribpolicy.PublishLocalOriginAS(1001, 0)
		ribpolicy.PublishLocalOriginAS(1002, 0)
	})

	require.NoError(t, r.ConfigureInstance("red", 1001, "red", []string{"eth1"}, &Config{
		Port:     179,
		RouterID: 0x02020202,
		LocalAS:  65010,
	}))
	require.NoError(t, r.ConfigureInstance("blue", 1002, "blue", []string{"eth2"}, &Config{
		Port:     179,
		RouterID: 0x03030303,
		LocalAS:  65020,
	}))

	// Adding a peer to an unconfigured VRF fails closed with an operator fix.
	unconf := newVRFTestPeerSettings("green", "customer-g", 65030, 65031, 0x04040404)
	unconfErr := r.AddPeerInInstance("green", unconf)
	require.Error(t, unconfErr)
	require.True(t, errors.Is(unconfErr, ErrInstanceNotFound))
	assert.Contains(t, unconfErr.Error(), "network instance green")

	// Identical neighbor (192.0.2.2) and local (192.0.2.1) across all three instances.
	defPS := newVRFTestPeerSettings("", "default-a", 65000, 65100, 0x01010101)
	redPS := newVRFTestPeerSettings("red", "customer-a", 65010, 65110, 0x02020202)
	redPS.OutTTL = 255
	redPS.MinTTL = 255
	bluePS := newVRFTestPeerSettings("blue", "customer-b", 65020, 65120, 0x03030303)

	require.NoError(t, r.AddPeer(defPS))
	require.NoError(t, r.AddPeerInInstance("red", redPS))
	require.NoError(t, r.AddPeerInInstance("blue", bluePS))

	defPeers := r.PeersInInstance("")
	redPeers := r.PeersInInstance("red")
	bluePeers := r.PeersInInstance("blue")
	require.Len(t, defPeers, 1)
	require.Len(t, redPeers, 1)
	require.Len(t, bluePeers, 1)
	assert.NotSame(t, defPeers[0], redPeers[0])
	assert.NotSame(t, redPeers[0], bluePeers[0])
	assert.Equal(t, uint32(65100), defPeers[0].Settings().PeerAS)
	assert.Equal(t, uint32(65110), redPeers[0].Settings().PeerAS)
	assert.Equal(t, uint32(65120), bluePeers[0].Settings().PeerAS)

	// RFC 6286 router-ID claims are isolated per instance.
	sRed := redPeers[0].newSession()
	sBlue := bluePeers[0].newSession()
	_, redClaimed := r.routerIDsFor("red").claim(redPeers[0], sRed, netip.MustParseAddr("192.0.2.2"), 65099, 0x0a000001)
	_, blueClaimed := r.routerIDsFor("blue").claim(bluePeers[0], sBlue, netip.MustParseAddr("192.0.2.2"), 65099, 0x0a000001)
	assert.True(t, redClaimed, "red must claim router-id independently")
	assert.True(t, blueClaimed, "blue must claim the same router-id without colliding with red")

	// AC-27: RestartUntil and ForwardingPreserved are scoped per instance.
	redUntil := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	r.SetInstanceRestartMarker("red", redUntil, true)
	r.SetInstanceRestartMarker("blue", time.Time{}, false)

	gotDefUntil, gotDefF := r.instanceRestartFlags("")
	gotRedUntil, gotRedF := r.instanceRestartFlags("red")
	gotBlueUntil, gotBlueF := r.instanceRestartFlags("blue")
	assert.True(t, gotDefUntil.IsZero())
	assert.False(t, gotDefF)
	assert.Equal(t, redUntil, gotRedUntil)
	assert.True(t, gotRedF)
	assert.True(t, gotBlueUntil.IsZero())
	assert.False(t, gotBlueF)

	// AC-26: GTSM publisher sends per-instance slices and withdraws only the removed instance.
	var gtsmMu sync.Mutex
	var defGTSMPeers []gtsm.Peer
	publishedByInst := make(map[string][]gtsm.Peer)
	tablesByInst := make(map[string]uint32)
	var removedInsts []string

	origDef, origInst, origRemove := setGTSMPeers, setGTSMPeersForInstance, removeGTSMInstance
	t.Cleanup(func() {
		setGTSMPeers = origDef
		setGTSMPeersForInstance = origInst
		removeGTSMInstance = origRemove
	})
	setGTSMPeers = func(peers []gtsm.Peer, _ []gtsm.Range) error {
		gtsmMu.Lock()
		defGTSMPeers = append([]gtsm.Peer(nil), peers...)
		gtsmMu.Unlock()
		return nil
	}
	setGTSMPeersForInstance = func(inst string, tableID uint32, _ string, peers []gtsm.Peer, _ []gtsm.Range) error {
		gtsmMu.Lock()
		publishedByInst[inst] = append([]gtsm.Peer(nil), peers...)
		tablesByInst[inst] = tableID
		gtsmMu.Unlock()
		return nil
	}
	removeGTSMInstance = func(inst string) error {
		gtsmMu.Lock()
		removedInsts = append(removedInsts, inst)
		gtsmMu.Unlock()
		return nil
	}

	r.publishGTSMKernelState()
	gtsmMu.Lock()
	assert.Empty(t, defGTSMPeers, "default peer has no GTSM")
	require.Len(t, publishedByInst["red"], 1, "red peer has GTSM")
	assert.Equal(t, uint32(1001), tablesByInst["red"])
	assert.Equal(t, uint8(255), publishedByInst["red"][0].Floor)
	assert.Empty(t, publishedByInst["blue"], "blue peer has no GTSM")
	gtsmMu.Unlock()

	// AC-22: Listener refusal and peer show fix name the VRF.
	r.mu.RLock()
	refusal := r.listenRefusalInInstance("blue", netip.MustParseAddr("192.0.2.1"), 179, syscall.EADDRNOTAVAIL)
	r.mu.RUnlock()
	assert.Contains(t, refusal.Problem(), "network instance blue bgp peer customer-b")
	assert.Equal(t, "ze show network instance blue bgp peer | limit ip 192.0.2.2", peerShowFixInInstance("blue", "192.0.2.2"))
	assert.Equal(t, "ze show bgp peer | limit ip 192.0.2.2", peerShowFixInInstance("", "192.0.2.2"))

	// AC-38: Report-bus warnings for the same peer IP in default and blue stay distinct.
	raisePrefixHoldInInstance("", "192.0.2.2", peerListenOwner(defPS), "ipv4/unicast")
	raisePrefixHoldInInstance("blue", "192.0.2.2", peerListenOwner(bluePS), "ipv4/unicast")
	warnings := report.Warnings()
	require.Len(t, warnings, 2, "default and blue must hold distinct warnings for 192.0.2.2")
	clearPrefixHoldInInstance("blue", "192.0.2.2")
	remaining := report.Warnings()
	require.Len(t, remaining, 1, "clearing blue must leave default's warning intact")
	assert.Empty(t, remaining[0].NetworkInstance)

	// Removing red tears down red peers and withdraws red's GTSM slice without disturbing default or blue.
	require.NoError(t, r.RemoveInstance("red"))
	assert.Empty(t, r.PeersInInstance("red"))
	assert.Len(t, r.PeersInInstance(""), 1, "default peer must survive red removal")
	assert.Len(t, r.PeersInInstance("blue"), 1, "blue peer must survive red removal")
	gtsmMu.Lock()
	assert.Contains(t, removedInsts, "red")
	gtsmMu.Unlock()
}

// TestBGPMetricsNameTheInstance verifies that BGP Prometheus series carry the
// network_instance label ("default" on the default instance and the VRF name
// on named instances) and that removing a named instance cleans up only its
// own series.
//
// VALIDATES: spec-vrf-4e-2 parent P-5.
// PREVENTS: unlabeled or default-clobbered BGP metrics across VRFs.
func TestBGPMetricsNameTheInstance(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()
	r := New(&Config{
		Port:       179,
		RouterID:   0x01010101,
		LocalAS:    65000,
		Standalone: true,
	})
	r.rmetrics = initReactorMetrics(reg, "1.0.0", "1.1.1.1", "65000")
	t.Cleanup(func() {
		ribpolicy.PublishLocalOriginAS(networkinstance.DefaultTableID, 0)
		ribpolicy.PublishLocalOriginAS(1001, 0)
		ribpolicy.PublishLocalOriginAS(1002, 0)
	})

	require.NoError(t, r.ConfigureInstance("red", 1001, "red", []string{"eth1"}, &Config{
		Port:     179,
		RouterID: 0x02020202,
		LocalAS:  65010,
	}))
	require.NoError(t, r.ConfigureInstance("blue", 1002, "blue", []string{"eth2"}, &Config{
		Port:     179,
		RouterID: 0x03030303,
		LocalAS:  65020,
	}))

	require.NoError(t, r.AddPeer(newVRFTestPeerSettings("", "def", 65000, 65100, 0x01010101)))
	require.NoError(t, r.AddPeerInInstance("red", newVRFTestPeerSettings("red", "r1", 65010, 65110, 0x02020202)))
	require.NoError(t, r.AddPeerInInstance("blue", newVRFTestPeerSettings("blue", "b1", 65020, 65120, 0x03030303)))

	body := scrapePromMetrics(t, reg)
	assert.Contains(t, body, `ze_info{local_as="65000",network_instance="default",router_id="1.1.1.1",version="1.0.0"} 1`)
	assert.Contains(t, body, `ze_info{local_as="65010",network_instance="red",router_id="2.2.2.2",version="1.0.0"} 1`)
	assert.Contains(t, body, `ze_info{local_as="65020",network_instance="blue",router_id="3.3.3.3",version="1.0.0"} 1`)
	assert.Contains(t, body, `ze_peers_configured{network_instance="default"} 1`)
	assert.Contains(t, body, `ze_peers_configured{network_instance="red"} 1`)
	assert.Contains(t, body, `ze_peers_configured{network_instance="blue"} 1`)

	require.NoError(t, r.RemoveInstance("red"))
	after := scrapePromMetrics(t, reg)
	assert.NotContains(t, after, `network_instance="red"`, "removed instance series must be deleted")
	assert.Contains(t, after, `ze_peers_configured{network_instance="default"} 1`)
	assert.Contains(t, after, `ze_peers_configured{network_instance="blue"} 1`)
}

// TestClientSessionFollowsInstance verifies AC-10: a named-instance listener
// waits via vrffollow when its VRF device is absent, reports a doctor finding
// naming the instance and device, opens automatically with TCP-MD5 and GTSM
// ListenTTL when the VRF device appears, reopens when the device is recreated
// with a new ifindex, and sets RealDialer.Device to the VRF name on outbound
// sessions.
//
// VALIDATES: spec-vrf-4e-2 AC-10.
// PREVENTS: named-instance listeners failing to follow VRF recreation or
// opening unbound sockets in the default instance.
func TestClientSessionFollowsInstance(t *testing.T) {
	var linksMu sync.Mutex
	links := map[string]int{} // red does not exist yet
	readLinks := func() (map[string]int, error) {
		linksMu.Lock()
		defer linksMu.Unlock()
		out := make(map[string]int, len(links))
		maps.Copy(out, links)
		return out, nil
	}

	follower := vrffollow.NewFollower(vrffollow.FollowerInputs{
		Clock:  clock.RealClock{},
		Links:  readLinks,
		Looked: func(error) {},
	})
	stopFollower := follower.Start()
	t.Cleanup(stopFollower)

	stubFactory := &vrfTestListenerFactory{}
	r := New(&Config{
		Port:       179,
		RouterID:   0x01010101,
		LocalAS:    65000,
		Standalone: true,
	})
	r.SetListenerFactory(stubFactory)
	r.SetVRFFollower(follower)
	t.Cleanup(func() {
		r.mu.Lock()
		r.stopAllListeners()
		r.mu.Unlock()
		ribpolicy.PublishLocalOriginAS(1001, 0)
	})

	require.NoError(t, r.ConfigureInstance("red", 1001, "red", []string{"eth1"}, &Config{
		Port:     179,
		RouterID: 0x02020202,
		LocalAS:  65010,
	}))
	redPS := newVRFTestPeerSettings("red", "customer-a", 65010, 65110, 0x02020202)
	redPS.MD5Key = "red-secret"
	redPS.OutTTL = 255
	redPS.MinTTL = 255
	require.NoError(t, r.AddPeerInInstance("red", redPS))

	// Check that the listener factory carries VRF device, MD5 key, and GTSM TTL.
	r.mu.Lock()
	factory := r.newListenerFactoryInInstance("red", "192.0.2.1:179", 179)
	vrfFac, ok := factory.(*vrfListenerFactory)
	require.True(t, ok, "named instance with follower must build a vrfListenerFactory")
	opts := vrfFac.opts.Load()
	require.NotNil(t, opts)
	assert.Equal(t, "red", opts.device)
	assert.Equal(t, uint8(255), opts.listenTTL)
	require.Len(t, opts.md5Peers, 1)
	assert.Equal(t, "red-secret", opts.md5Peers[0].Key)

	// Open listener while VRF device "red" is absent: waits instead of failing.
	r.ctx = t.Context() // The reactor is not started, and a listener takes its context.
	r.listenersStarted = true
	require.NoError(t, r.startListenerForAddressPortInInstance("red", netip.MustParseAddr("192.0.2.1"), 179))
	r.mu.Unlock()

	assert.Equal(t, 0, stubFactory.openCount(), "no socket opens before VRF device exists")
	findings := r.vrfListenerWaitFindings()
	require.Len(t, findings, 1, "doctor must report waiting VRF listener")
	assert.Contains(t, findings[0].Message, "network instance red")
	assert.Contains(t, findings[0].Message, "VRF device red")
	assert.Equal(t, "ze show network instance red", findings[0].Fix)

	// Create VRF device "red" (ifindex 42): listener opens automatically and doctor finding clears.
	linksMu.Lock()
	links["red"] = 42
	linksMu.Unlock()
	follower.Look()

	require.Eventually(t, func() bool {
		return stubFactory.openCount() == 1 && len(r.vrfListenerWaitFindings()) == 0
	}, 2*time.Second, 10*time.Millisecond, "listener must open once VRF device appears")

	// Recreate VRF device "red" with a new ifindex (99): listener reopens.
	linksMu.Lock()
	links["red"] = 99
	linksMu.Unlock()
	follower.Look()

	require.Eventually(t, func() bool {
		return stubFactory.openCount() == 2
	}, 2*time.Second, 10*time.Millisecond, "listener must reopen when VRF device gets a new ifindex")

	// Outbound dialer binds to VRF device "red" for red peers and "" for default peers.
	redSess := NewSession(redPS)
	assert.Equal(t, "red", redSess.mergedRealDialer(&network.RealDialer{}).Device)
	defPS := newVRFTestPeerSettings("", "def", 65000, 65100, 0x01010101)
	defSess := NewSession(defPS)
	assert.Empty(t, defSess.mergedRealDialer(&network.RealDialer{}).Device)
}

// TestCaptureFileNamesInstance verifies AC-45: peer captures write
// bgp-<peer>.jsonl in the default instance and bgp-<instance>-<peer>.jsonl in
// a named instance, keeping files disjoint when two instances capture the same
// neighbor IP in one directory.
//
// VALIDATES: spec-vrf-4e-2 AC-45.
// PREVENTS: named-instance peer captures overwriting default-instance files.
func TestCaptureFileNamesInstance(t *testing.T) {
	v4 := netip.MustParseAddr("192.0.2.2")
	v6 := netip.MustParseAddr("2001:db8::2")

	assert.Equal(t, "bgp-192.0.2.2.jsonl", captureFileNameForInstance("", v4))
	assert.Equal(t, "bgp-192.0.2.2.jsonl", captureFileNameForInstance("default", v4))
	assert.Equal(t, "bgp-red-192.0.2.2.jsonl", captureFileNameForInstance("red", v4))
	assert.Equal(t, "bgp-red-2001_db8__2.jsonl", captureFileNameForInstance("red", v6))

	dir := t.TempDir()
	cfg := CaptureSettings{Enabled: true, Directory: dir, MaximumSize: 10, OnLimit: CaptureLimitRotate}
	defPS := newVRFTestPeerSettings("", "def", 65000, 65100, 0x01010101)
	defPS.Capture = cfg
	redPS := newVRFTestPeerSettings("red", "customer-a", 65010, 65110, 0x02020202)
	redPS.Capture = cfg

	clk := sim.NewFakeClock(time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC))
	defIn := newCaptureInput(defPS, false, clk, nil)
	redIn := newCaptureInput(redPS, false, clk, nil)

	assert.Equal(t, filepath.Join(dir, "bgp-192.0.2.2.jsonl"), defIn.Path())
	assert.Equal(t, filepath.Join(dir, "bgp-red-192.0.2.2.jsonl"), redIn.Path())
	assert.Empty(t, defIn.peerInstance())
	assert.Equal(t, "red", redIn.peerInstance())
}

// TestReactorReadsAddressesOfItsInstance verifies AC-40: the single Reactor's
// address watch reads per-instance prefixes, DAD state, and owed-address state,
// starts and stops each instance's listeners independently, and stamps
// network-instance on (bgp, listener-ready) only for named instances.
//
// VALIDATES: spec-vrf-4e-2 AC-40.
// PREVENTS: a named instance's address/DAD state leaking into default or vice versa.
func TestReactorReadsAddressesOfItsInstance(t *testing.T) {
	origRead := readAddressTableInInstance
	origOwed := addressOwedInInstance
	origDetect := addressInDetectionInInstance
	t.Cleanup(func() {
		readAddressTableInInstance = origRead
		addressOwedInInstance = origOwed
		addressInDetectionInInstance = origDetect
		ribpolicy.PublishLocalOriginAS(1001, 0)
	})

	v6Addr := netip.MustParseAddr("2001:db8::1")
	owedAddr := netip.MustParseAddr("198.51.100.1")
	addressInDetectionInInstance = func(instance string, addr netip.Addr) (bool, error) {
		return canonicalInstance(instance) == "red" && addr == v6Addr, nil
	}
	addressOwedInInstance = func(instance string, addr netip.Addr) bool {
		return canonicalInstance(instance) == "red" && addr == owedAddr
	}

	assert.Equal(t, listenerWaitDetection, listenerWaitForInInstance("red", v6Addr))
	assert.Equal(t, listenerWaitNone, listenerWaitForInInstance("", v6Addr))
	assert.Equal(t, listenerWaitOwed, listenerWaitForInInstance("red", owedAddr))
	assert.Equal(t, listenerWaitNone, listenerWaitForInInstance("", owedAddr))

	var prefixesMu sync.Mutex
	prefixesByInst := map[string][]netip.Prefix{
		"":    nil,
		"red": nil,
	}
	readAddressTableInInstance = func(instance string) ([]netip.Prefix, error) {
		prefixesMu.Lock()
		defer prefixesMu.Unlock()
		return append([]netip.Prefix(nil), prefixesByInst[canonicalInstance(instance)]...), nil
	}

	bus := &operationEventBus{}
	readReadyPayloads := func() []bgpListenerReadyPayload {
		var out []bgpListenerReadyPayload
		for _, ev := range bus.events {
			if ev.EventType != bgpevents.EventListenerReady {
				continue
			}
			raw, ok := ev.Payload.(string)
			if !ok {
				continue
			}
			var p bgpListenerReadyPayload
			require.NoError(t, json.Unmarshal([]byte(raw), &p))
			out = append(out, p)
		}
		return out
	}

	stubFactory := &vrfTestListenerFactory{}
	r := New(&Config{Port: 179, RouterID: 0x01010101, LocalAS: 65000, Standalone: true})
	r.ctx = t.Context()
	r.SetListenerFactory(stubFactory)
	r.SetEventBus(bus)
	t.Cleanup(func() {
		r.mu.Lock()
		r.stopAllListeners()
		r.mu.Unlock()
	})

	require.NoError(t, r.ConfigureInstance("red", 1001, "red", []string{"eth1"}, &Config{Port: 179, RouterID: 0x02020202, LocalAS: 65010}))
	require.NoError(t, r.AddPeer(newVRFTestPeerSettings("", "def", 65000, 65100, 0x01010101)))
	require.NoError(t, r.AddPeerInInstance("red", newVRFTestPeerSettings("red", "customer-a", 65010, 65110, 0x02020202)))

	syncer := &addressSync{r: r}
	r.mu.Lock()
	syncer.record()
	r.mu.Unlock()

	// Add 192.0.2.1/24 to red only: only red binds and emits listener-ready with network-instance="red".
	prefixesMu.Lock()
	prefixesByInst["red"] = []netip.Prefix{netip.MustParsePrefix("192.0.2.1/24")}
	prefixesMu.Unlock()
	syncer.apply()

	r.mu.RLock()
	assert.Empty(t, r.listenerMapLocked(""), "default must not bind on red's address")
	assert.Len(t, r.listenerMapLocked("red"), 1, "red must bind on its own address")
	r.mu.RUnlock()

	readyPayloads := readReadyPayloads()
	require.Len(t, readyPayloads, 1)
	assert.Equal(t, bgpListenerReadyPayload{Address: "192.0.2.1", NetworkInstance: "red"}, readyPayloads[0])

	// Add 192.0.2.1/24 to default: default binds and omits network-instance.
	prefixesMu.Lock()
	prefixesByInst[""] = []netip.Prefix{netip.MustParsePrefix("192.0.2.1/24")}
	prefixesMu.Unlock()
	syncer.apply()

	readyPayloads = readReadyPayloads()
	require.Len(t, readyPayloads, 2)
	assert.Equal(t, bgpListenerReadyPayload{Address: "192.0.2.1", NetworkInstance: ""}, readyPayloads[1])

	// Remove 192.0.2.1/24 from red: only red's listener closes; default stays open.
	prefixesMu.Lock()
	prefixesByInst["red"] = nil
	prefixesMu.Unlock()
	syncer.apply()

	r.mu.RLock()
	assert.Len(t, r.listenerMapLocked(""), 1, "default listener must survive red address removal")
	assert.Empty(t, r.listenerMapLocked("red"), "red listener must stop when its address is removed")
	r.mu.RUnlock()
}

// TestPeerOfInstanceIsDormantWithoutItsAddress verifies AC-32: a peer in VRF
// red probes local address presence against device "red", stays dormant when
// only the default instance holds that IP, names network instance red in its
// doctor finding, and becomes eligible once red holds the address.
//
// VALIDATES: spec-vrf-4e-2 AC-32.
// PREVENTS: VRF peers probing the default instance for local-address presence.
func TestPeerOfInstanceIsDormantWithoutItsAddress(t *testing.T) {
	origAsk := askLocalAddress
	t.Cleanup(func() {
		askLocalAddress = origAsk
		ribpolicy.PublishLocalOriginAS(1001, 0)
	})

	var redHasAddr atomic.Bool
	askLocalAddress = func(addr netip.Addr, device string) (network.AddressPresence, error) {
		if addr != netip.MustParseAddr("192.0.2.1") {
			return network.AddressAbsent, nil
		}
		if device == "" {
			return network.AddressPresent, nil
		}
		if device == "red" && redHasAddr.Load() {
			return network.AddressPresent, nil
		}
		return network.AddressAbsent, nil
	}

	clk := sim.NewFakeClock(time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC))
	r := New(&Config{Port: 179, RouterID: 0x01010101, LocalAS: 65000, Standalone: true})
	r.SetClock(clk)
	require.NoError(t, r.ConfigureInstance("red", 1001, "red", []string{"eth1"}, &Config{Port: 179, RouterID: 0x02020202, LocalAS: 65010}))

	defPS := newVRFTestPeerSettings("", "def", 65000, 65100, 0x01010101)
	redPS := newVRFTestPeerSettings("red", "customer-a", 65010, 65110, 0x02020202)
	require.NoError(t, r.AddPeer(defPS))
	require.NoError(t, r.AddPeerInInstance("red", redPS))

	defPeer := r.PeersInInstance("")[0]
	redPeer := r.PeersInInstance("red")[0]

	_, defAllows := defPeer.localAddressAllowsStart()
	_, redAllows := redPeer.localAddressAllowsStart()
	assert.True(t, defAllows, "default peer must be allowed to start when default holds 192.0.2.1")
	assert.False(t, redAllows, "red peer must stay dormant when red does not hold 192.0.2.1")

	// Doctor finding after addressWaitReportAfter names network instance red and its set command.
	redPeer.mu.Lock()
	redPeer.setAddressWaitLocked(netip.MustParseAddr("192.0.2.1"))
	redPeer.mu.Unlock()
	clk.Add(addressWaitReportAfter + time.Second)
	finding, ok := redPeer.addressWaitFinding(redPeer.Settings())
	require.True(t, ok, "dormant VRF peer past threshold must produce a doctor finding")
	assert.Contains(t, finding.Message, "in network instance red")
	assert.Contains(t, finding.Message, "set network instance red bgp peer customer-a connection local ip <address>")

	// Restoring the address in red allows the peer to start.
	redHasAddr.Store(true)
	_, redAllowsAfter := redPeer.localAddressAllowsStart()
	assert.True(t, redAllowsAfter, "red peer must wake once red holds 192.0.2.1")
}

// TestLocalOriginASPerTable verifies AC-42: ConfigureInstance publishes each
// instance's local origin AS into its own routing table, setting LocalAS=0 or
// removing the instance clears that table's published AS to 0, and every other
// table's published AS stays untouched.
//
// VALIDATES: spec-vrf-4e-2 AC-42.
// PREVENTS: stale local origin AS lingering on a VRF table after BGP removal.
func TestLocalOriginASPerTable(t *testing.T) {
	r := New(&Config{Port: 179, RouterID: 0x01010101, LocalAS: 65000, Standalone: true})
	t.Cleanup(func() {
		ribpolicy.PublishLocalOriginAS(networkinstance.DefaultTableID, 0)
		ribpolicy.PublishLocalOriginAS(1001, 0)
		ribpolicy.PublishLocalOriginAS(1002, 0)
	})

	require.NoError(t, r.ConfigureInstance("", networkinstance.DefaultTableID, "", nil, &Config{Port: 179, RouterID: 0x01010101, LocalAS: 65000}))
	require.NoError(t, r.ConfigureInstance("red", 1001, "red", []string{"eth1"}, &Config{Port: 179, RouterID: 0x02020202, LocalAS: 65010}))
	require.NoError(t, r.ConfigureInstance("blue", 1002, "blue", []string{"eth2"}, &Config{Port: 179, RouterID: 0x03030303, LocalAS: 65020}))

	asnDef, okDef := ribpolicy.LocalOriginAS(networkinstance.DefaultTableID)
	asnRed, okRed := ribpolicy.LocalOriginAS(1001)
	asnBlue, okBlue := ribpolicy.LocalOriginAS(1002)
	assert.True(t, okDef)
	assert.Equal(t, uint32(65000), asnDef)
	assert.True(t, okRed)
	assert.Equal(t, uint32(65010), asnRed)
	assert.True(t, okBlue)
	assert.Equal(t, uint32(65020), asnBlue)

	// Clearing red's LocalAS clears table 1001 without disturbing default or blue.
	require.NoError(t, r.ConfigureInstance("red", 1001, "red", []string{"eth1"}, &Config{Port: 179, RouterID: 0x02020202, LocalAS: 0}))
	_, okRed = ribpolicy.LocalOriginAS(1001)
	assert.False(t, okRed, "clearing LocalAS must clear table 1001 origin AS")
	asnDef, okDef = ribpolicy.LocalOriginAS(networkinstance.DefaultTableID)
	assert.True(t, okDef)
	assert.Equal(t, uint32(65000), asnDef)
	asnBlue, okBlue = ribpolicy.LocalOriginAS(1002)
	assert.True(t, okBlue)
	assert.Equal(t, uint32(65020), asnBlue)

	// Re-publishing and then removing red clears table 1001 again.
	require.NoError(t, r.ConfigureInstance("red", 1001, "red", []string{"eth1"}, &Config{Port: 179, RouterID: 0x02020202, LocalAS: 65011}))
	asnRed, okRed = ribpolicy.LocalOriginAS(1001)
	assert.True(t, okRed)
	assert.Equal(t, uint32(65011), asnRed)

	require.NoError(t, r.RemoveInstance("red"))
	_, okRed = ribpolicy.LocalOriginAS(1001)
	assert.False(t, okRed, "removing red must clear table 1001 origin AS")
	asnDef, okDef = ribpolicy.LocalOriginAS(networkinstance.DefaultTableID)
	assert.True(t, okDef)
	assert.Equal(t, uint32(65000), asnDef)
	asnBlue, okBlue = ribpolicy.LocalOriginAS(1002)
	assert.True(t, okBlue)
	assert.Equal(t, uint32(65020), asnBlue)
}

// VALIDATES: reactorAPIAdapter implements all six plugin.ReactorInstance*
// interfaces and all optional CLI *InInstance interfaces, routing overlapping-IP
// operations, selectors, static peer introspection, stats, and policy dry-run
// strictly inside the named network instance without touching sibling VRFs.
// PREVENTS: VRF-scoped CLI verbs or plugin coordinator RPCs missing the single
// multi-VRF reactor adapter or falling back to default-instance peers.
func TestReactorAPIAdapterInstanceIsolation(t *testing.T) {
	r := New(&Config{
		RouterID:    0x01010101,
		LocalAS:     65000,
		UpdateDelay: UpdateDelay{MaxDelay: 30 * time.Second},
	})
	require.NoError(t, r.ConfigureInstance("red", 1001, "vrf-red", nil, &Config{
		RouterID: 0x02020202,
		LocalAS:  65010,
	}))
	require.NoError(t, r.ConfigureInstance("blue", 1002, "vrf-blue", nil, &Config{
		RouterID: 0x03030303,
		LocalAS:  65020,
	}))

	overlap := netip.MustParseAddr("192.0.2.2")
	defPeer := NewPeerSettings(overlap, 65000, 65100, 0x01010101)
	defPeer.Name = "def-edge"
	redPeer := NewPeerSettings(overlap, 65010, 65110, 0x02020202)
	redPeer.Name = "red-edge"
	bluePeer := NewPeerSettings(overlap, 65020, 65120, 0x03030303)
	bluePeer.Name = "blue-edge"

	require.NoError(t, r.AddPeerInInstance("", defPeer))
	require.NoError(t, r.AddPeerInInstance("red", redPeer))
	require.NoError(t, r.AddPeerInInstance("blue", bluePeer))

	adapter := &reactorAPIAdapter{r: r}
	var iface any = adapter

	// All 6 plugin.ReactorInstance* interfaces.
	introspector, ok := iface.(plugin.ReactorInstanceIntrospector)
	require.True(t, ok, "adapter must implement plugin.ReactorInstanceIntrospector")
	controller, ok := iface.(plugin.ReactorInstancePeerController)
	require.True(t, ok, "adapter must implement plugin.ReactorInstancePeerController")
	startup, ok := iface.(plugin.ReactorInstanceStartupCoordinator)
	require.True(t, ok, "adapter must implement plugin.ReactorInstanceStartupCoordinator")
	cacheCoord, ok := iface.(plugin.ReactorInstanceCacheCoordinator)
	require.True(t, ok, "adapter must implement plugin.ReactorInstanceCacheCoordinator")
	relayCoord, ok := iface.(plugin.ReactorInstanceRelayCoordinator)
	require.True(t, ok, "adapter must implement plugin.ReactorInstanceRelayCoordinator")
	boundCoord, ok := iface.(plugin.ReactorInstanceBoundForwardCoordinator)
	require.True(t, ok, "adapter must implement plugin.ReactorInstanceBoundForwardCoordinator")
	_ = startup
	_ = cacheCoord
	_ = relayCoord
	_ = boundCoord

	// Optional CLI and route-refresh *InInstance interfaces.
	type cliInstanceSurface interface {
		StatsInInstance(networkInstance string) plugin.ReactorStats
		UpdateDelayStatusInInstance(networkInstance string) plugin.UpdateDelayStatus
		AppliedStaticPeersInInstance(networkInstance string) ([]plugin.AppliedPeerInfo, error)
		AddDynamicPeerWithGrantInInstance(networkInstance string, addr netip.Addr, tree map[string]any, createdBy string, grantedEndpoints []string) error
		WithdrawAdvertisedInInstance(ctx context.Context, networkInstance string, sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) (int, error)
		ForwardUpdateInInstance(networkInstance string, sel *selector.Selector, id uint64, pluginName string, sender plugin.Sender) error
		SendRawMessageInInstance(networkInstance string, peerAddr netip.Addr, msgType uint8, payload []byte, sender plugin.Sender) error
		SendRefreshInInstance(networkInstance string, sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error
		SendBoRRInInstance(networkInstance string, sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error
		SendEoRRInInstance(networkInstance string, sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error
		SendBoundRefreshInInstance(ctx context.Context, networkInstance string, sel *selector.Selector, afi uint16, safi uint8, action rpc.SelectedRefreshAction, sender plugin.Sender) (lastUpdate uint64, err error)
		SoftClearPeerInInstance(networkInstance string, sel *selector.Selector, sender plugin.Sender) ([]string, error)
	}
	cli, ok := iface.(cliInstanceSurface)
	require.True(t, ok, "adapter must implement all optional CLI and route-refresh *InInstance methods")

	// PeersInInstance isolates overlapping IP per VRF.
	defPeers := introspector.PeersInInstance("")
	require.Len(t, defPeers, 1)
	assert.Equal(t, "def-edge", defPeers[0].Name)
	assert.Empty(t, defPeers[0].NetworkInstance)
	assert.Equal(t, defPeers, introspector.PeersInInstance(networkinstance.DefaultName))

	redPeers := introspector.PeersInInstance("red")
	require.Len(t, redPeers, 1)
	assert.Equal(t, "red-edge", redPeers[0].Name)
	assert.Equal(t, "red", redPeers[0].NetworkInstance)

	bluePeers := introspector.PeersInInstance("blue")
	require.Len(t, bluePeers, 1)
	assert.Equal(t, "blue-edge", bluePeers[0].Name)
	assert.Equal(t, "blue", bluePeers[0].NetworkInstance)
	assert.Empty(t, introspector.PeersInInstance("unknown"))

	// StatsInInstance and UpdateDelayStatusInInstance never echo default into named VRFs.
	defStats := cli.StatsInInstance("")
	redStats := cli.StatsInInstance("red")
	unknownStats := cli.StatsInInstance("unknown")
	assert.Equal(t, uint32(65000), defStats.LocalAS)
	assert.Equal(t, 1, defStats.PeerCount)
	assert.Equal(t, uint32(65010), redStats.LocalAS)
	assert.Equal(t, uint32(0x02020202), redStats.RouterID)
	assert.Equal(t, 1, redStats.PeerCount)
	assert.Zero(t, unknownStats.LocalAS)
	assert.Zero(t, unknownStats.PeerCount)

	assert.True(t, cli.UpdateDelayStatusInInstance("").Configured)
	assert.False(t, cli.UpdateDelayStatusInInstance("red").Configured)

	// Disable/Enable in red touches only red's overlapping peer.
	require.NoError(t, controller.DisablePeerInInstance("red", overlap, "vrf maintenance"))
	assert.True(t, introspector.PeersInInstance("red")[0].AdministrativeDown)
	assert.False(t, introspector.PeersInInstance("")[0].AdministrativeDown)
	assert.False(t, introspector.PeersInInstance("blue")[0].AdministrativeDown)
	require.NoError(t, controller.EnablePeerInInstance("red", overlap))
	assert.False(t, introspector.PeersInInstance("red")[0].AdministrativeDown)

	// Unknown instance operations fail closed rather than falling through to default.
	assert.ErrorIs(t, controller.DisablePeerInInstance("unknown", overlap, ""), ErrPeerNotFound)
	assert.ErrorIs(t, cli.SendRawMessageInInstance("unknown", overlap, 4, nil, plugin.OperatorSender()), ErrPeerNotFound)
	_, err := cli.WithdrawAdvertisedInInstance(t.Context(), "unknown", selector.Addr(overlap), 0, 0, plugin.OperatorSender())
	assert.ErrorIs(t, err, route.ErrNoPeersMatch)

	// ContextWithInstance scopes WithdrawAdvertised to the named VRF.
	ctxUnknown := command.ContextWithInstance(t.Context(), "unknown")
	_, err = adapter.WithdrawAdvertised(ctxUnknown, selector.Addr(overlap), 0, 0, plugin.OperatorSender())
	assert.ErrorIs(t, err, route.ErrNoPeersMatch)

	// AppliedStaticPeersInInstance reads network > instance > <name> > bgp without mixing default.
	adapter.SetConfigTree(map[string]any{
		"bgp": map[string]any{
			"router-id": "1.1.1.1",
			"session": map[string]any{
				"asn": map[string]any{"local": "65000"},
			},
			"peer": map[string]any{
				"def-static": map[string]any{
					"connection": map[string]any{
						"remote": map[string]any{"ip": "192.0.2.2"},
						"local":  map[string]any{"ip": "192.0.2.1"},
					},
					"session": map[string]any{
						"asn": map[string]any{"remote": "65100"},
					},
				},
			},
		},
		"network": map[string]any{
			"instance": map[string]any{
				"red": map[string]any{
					"bgp": map[string]any{
						"router-id": "2.2.2.2",
						"session": map[string]any{
							"asn": map[string]any{"local": "65010"},
						},
						"peer": map[string]any{
							"red-static": map[string]any{
								"connection": map[string]any{
									"remote": map[string]any{"ip": "192.0.2.2"},
									"local":  map[string]any{"ip": "192.0.2.1"},
								},
								"session": map[string]any{
									"asn": map[string]any{"remote": "65110"},
								},
							},
						},
					},
				},
			},
		},
	})
	defStatic, err := cli.AppliedStaticPeersInInstance("")
	require.NoError(t, err)
	require.Len(t, defStatic, 1)
	assert.Equal(t, "def-static", defStatic[0].Name)

	redStatic, err := cli.AppliedStaticPeersInInstance("red")
	require.NoError(t, err)
	require.Len(t, redStatic, 1)
	assert.Equal(t, "red-static", redStatic[0].Name)

	blueStatic, err := cli.AppliedStaticPeersInInstance("blue")
	require.NoError(t, err)
	assert.Empty(t, blueStatic)

	// PolicyDryRun resolves a named-VRF peer by its globally unique PeerOwner.
	redOwner := introspector.PeersInInstance("red")[0].PeerOwner
	require.NotZero(t, redOwner)
	dryRes, err := adapter.PolicyDryRun(redOwner, directionImport, "", dryRunUpdateBody(t), true, "")
	require.NoError(t, err)
	assert.Equal(t, overlap.String(), dryRes.Peer)

	// RemovePeerInInstance removes only red's overlapping peer.
	require.NoError(t, controller.RemovePeerInInstance("red", overlap))
	assert.Empty(t, introspector.PeersInInstance("red"))
	assert.Len(t, introspector.PeersInInstance(""), 1)
	assert.Len(t, introspector.PeersInInstance("blue"), 1)
}

// VALIDATES: accepted VRF connections wrapped by vrfnet.WrapConnInstance expose
// their underlying *net.TCPAddr and *net.TCPConn to connectedTransport,
// inboundSource, and TCP socket tuning so next-hop self and GTSM work on
// passive VRF peers.
// PREVENTS: ErrNextHopSelfNoLocal and skipped TCP/GTSM tuning on accepted
// named-VRF connections returned by vrffollow.Listener.
func TestWrappedVRFConnResolvesTransportAndTCPConn(t *testing.T) {
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = ln.Close() }()

	acceptedCh := make(chan net.Conn, 1)
	go func() {
		c, acceptErr := ln.Accept()
		if acceptErr == nil {
			acceptedCh <- c
		}
	}()

	var dialer net.Dialer
	client, err := dialer.DialContext(t.Context(), "tcp4", ln.Addr().String())
	require.NoError(t, err)
	defer func() { _ = client.Close() }()

	rawServer := <-acceptedCh
	defer func() { _ = rawServer.Close() }()

	scope, err := networkinstance.NamedScope("red")
	require.NoError(t, err)
	wrapped := vrfnet.WrapConnInstance(rawServer, scope)

	tcp, ok := unwrapTCPConn(wrapped)
	require.True(t, ok, "unwrapTCPConn must recover *net.TCPConn from vrfnet-wrapped conn")
	assert.Equal(t, rawServer, tcp)

	transport := connectedTransport(wrapped)
	assert.Equal(t, netip.MustParseAddr("127.0.0.1"), transport.local)
	assert.NotZero(t, transport.localPort)
	assert.NotZero(t, transport.remotePort)
	assert.Equal(t, netip.MustParseAddr("127.0.0.1"), inboundSource(wrapped))
}

// VALIDATES: installConnection refuses to overwrite an already-installed
// Session.conn with ErrAlreadyConnected when an outbound Connect races with an
// inbound Accept on the same Session.
// PREVENTS: simultaneous-open races overwriting s.conn, leaking the accepted
// socket open, and leaving the peer stuck in OpenSent until hold-time expiry.
func TestInstallConnectionRefusesOverwriteWhenAlreadyConnected(t *testing.T) {
	settings := &PeerSettings{
		Address:  netip.MustParseAddr("192.0.2.2"),
		Port:     DefaultBGPPort,
		PeerAS:   65001,
		LocalAS:  65000,
		RouterID: 0x0a000001,
	}
	s := NewSession(settings)
	require.NoError(t, s.Start())

	firstA, firstB := net.Pipe()
	defer func() { _ = firstA.Close(); _ = firstB.Close() }()
	secondA, secondB := net.Pipe()
	defer func() { _ = secondA.Close(); _ = secondB.Close() }()

	// Drain the OPEN written by Accept so installConnection completes cleanly.
	drainDone := make(chan struct{})
	go func() {
		defer close(drainDone)
		buf := make([]byte, 512)
		_, _ = firstB.Read(buf)
	}()

	require.NoError(t, s.Accept(firstA))
	<-drainDone

	err := s.installConnection(secondA, true)
	assert.ErrorIs(t, err, ErrAlreadyConnected)
	assert.Equal(t, firstA, s.Conn(), "existing winning connection must not be overwritten")
}

// VALIDATES: acceptOrReject routes an inbound connection arriving while an
// outbound installConnection holds s.conn + s.openMu (before the FSM moves from
// Connect to OpenSent) into RFC 4271 Section 6.8 collision tracking instead of
// parking it in peer.inbound until the outbound session expires.
// PREVENTS: symmetric simultaneous-open deadlock where two active/passive BGP
// peers both park each other's inbound TCP socket in peer.inbound and hang in
// OpenSent until openwait/hold-time expiry.
func TestAcceptOrRejectTracksCollisionDuringConnectInstallWindow(t *testing.T) {
	r := New(&Config{})
	settings := &PeerSettings{
		Address:    netip.MustParseAddr("192.0.2.2"),
		Port:       DefaultBGPPort,
		PeerAS:     65001,
		LocalAS:    65000,
		RouterID:   0x0a000001,
		Connection: ConnectionBoth,
	}
	peer := NewPeer(settings)
	session := peer.newSession()
	require.NoError(t, session.Start())

	outA, outB := net.Pipe()
	defer func() { _ = outA.Close(); _ = outB.Close() }()
	inA, inB := net.Pipe()
	defer func() { _ = inA.Close(); _ = inB.Close() }()

	// Simulate the exact installConnection race window: s.openMu is held and
	// s.conn is published while the FSM is still in StateConnect.
	session.openMu.Lock()
	session.mu.Lock()
	session.conn = outA
	session.mu.Unlock()
	peer.mu.Lock()
	peer.session = session
	peer.mu.Unlock()

	acceptDone := make(chan bool, 1)
	go func() {
		acceptDone <- r.acceptOrReject(inA, peer, nil)
	}()

	// Let installConnection transition the FSM to OpenSent and release openMu.
	require.NoError(t, session.fsm.Event(fsm.EventTCPConnectionConfirmed))
	session.unlockOpen()

	// Drain any OPEN written to the collision candidate socket so teardown is fast.
	go func() {
		buf := make([]byte, 512)
		_, _ = inB.Read(buf)
	}()

	select {
	case handled := <-acceptDone:
		require.True(t, handled)
	case <-time.After(5 * time.Second):
		t.Fatal("acceptOrReject timed out waiting for installConnection to settle")
	}

	peer.mu.RLock()
	hasInbound := peer.inbound != nil
	hasPending := peer.pending != nil
	peer.mu.RUnlock()
	assert.False(t, hasInbound, "inbound socket must not be parked in peer.inbound during a live Connect install")
	assert.True(t, hasPending, "inbound socket must enter RFC 4271 Section 6.8 collision tracking")

	peer.mu.Lock()
	peer.stopping.Store(true)
	peer.mu.Unlock()
	_ = inB.Close()
	peer.incomingWG.Wait()
}
