// Design: docs/architecture/plugin/rib-storage-design.md -- when a deferred family and a network instance are complete
// Related: selection_completion.go -- selectionCompletion, selectionFeeds
// Related: selection_deferral.go -- selectionDeferral, reselectDeferredFamily

package rib

import (
	"encoding/json"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// selectionLog records the three selection events in the order the bus sends
// them. onFamily, when set, runs inside the delivery of a family event, so it
// sees the Loc-RIB as a subscriber does.
type selectionLog struct {
	mu       sync.Mutex
	lines    []string
	onFamily func(event *ribevents.FamilySelectionCompleteEvent)
}

func selectionLogInstance(name string) string {
	if name == "" {
		return ni.DefaultName
	}
	return name
}

func (l *selectionLog) add(parts ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, strings.Join(parts, " "))
}

func (l *selectionLog) snapshot() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.lines)
}

// take returns what was recorded and starts an empty log.
func (l *selectionLog) take() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	lines := l.lines
	l.lines = nil
	return lines
}

func newSelectionLog(t *testing.T) *selectionLog {
	t.Helper()
	bus := newRFC4724TestBus()
	previous := getEventBus()
	SetEventBus(bus)
	log := &selectionLog{}
	ends := []func(){
		ribevents.SelectionDeferred.Subscribe(bus, func(event *ribevents.SelectionDeferredEvent) {
			log.add("deferred", selectionLogInstance(event.NetworkInstance), event.MaxDelay.String())
		}),
		ribevents.FamilySelectionComplete.Subscribe(bus, func(event *ribevents.FamilySelectionCompleteEvent) {
			if log.onFamily != nil {
				log.onFamily(event)
			}
			log.add("family", selectionLogInstance(event.NetworkInstance), event.Family.String())
		}),
		ribevents.SelectionComplete.Subscribe(bus, func(event *ribevents.SelectionCompleteEvent) {
			log.add("complete", selectionLogInstance(event.NetworkInstance))
		}),
	}
	t.Cleanup(func() {
		for _, end := range ends {
			end()
		}
		if previous != nil {
			SetEventBus(previous)
		}
	})
	return log
}

// deferralSpec is the configuration of one network instance in these tests.
type deferralSpec struct {
	table      uint32
	bgp        bool
	maxDelay   string // left out when empty
	peer       string
	more       map[string]any // further peers by name, beside the one of peer
	importFrom string         // import ipv4 of this instance
	importRT   []string
}

func deferralBGP(spec *deferralSpec) map[string]any {
	bgp := map[string]any{"router-id": "192.0.2.1", "local-as": 65000}
	if spec.maxDelay != "" {
		bgp["update-delay"] = map[string]any{"max-delay": spec.maxDelay}
	}
	peers := make(map[string]any, 1+len(spec.more))
	if spec.peer != "" {
		peers["p"] = deferralPeer(spec.peer)
	}
	maps.Copy(peers, spec.more)
	if len(peers) > 0 {
		bgp["peer"] = peers
	}
	return bgp
}

// deferralPeer is the configuration of one static peer.
func deferralPeer(address string) map[string]any {
	return map[string]any{"connection": map[string]any{"remote": map[string]any{"ip": address}}}
}

func deferralJSON(t *testing.T, value map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return string(raw)
}

func deferralImport(source string) map[string]any {
	return map[string]any{"from": map[string]any{source: map[string]any{"ipv4": true}}}
}

func deferralSections(t *testing.T, defaultSpec deferralSpec, named map[string]deferralSpec) []sdk.ConfigSection {
	t.Helper()
	sections := []sdk.ConfigSection{
		{Root: configRootBGP, Data: deferralJSON(t, map[string]any{"bgp": deferralBGP(&defaultSpec)})},
	}
	instances := make(map[string]any, len(named))
	for name := range named {
		spec := named[name]
		entry := map[string]any{ni.TableLeaf: spec.table}
		if spec.importFrom != "" {
			entry["import"] = deferralImport(spec.importFrom)
		}
		if len(spec.importRT) > 0 {
			entry[ni.RouteDistinguisherLeaf] = "65000:900"
			entry[ni.RouteTargetContainer] = map[string]any{ni.RouteTargetImportLeaf: spec.importRT}
		}
		if spec.bgp {
			bgp := deferralBGP(&spec)
			entry["bgp"] = bgp
			sections = append(sections, sdk.ConfigSection{
				Root:            instanceRootBGP,
				NetworkInstance: name,
				Table:           spec.table,
				Data: deferralJSON(t, map[string]any{"network": map[string]any{
					"instance": map[string]any{name: map[string]any{"bgp": bgp}},
				}}),
			})
		}
		instances[name] = entry
	}
	network := map[string]any{ni.InstanceListKey: instances}
	if defaultSpec.importFrom != "" {
		network["import"] = deferralImport(defaultSpec.importFrom)
	}
	return append(sections, sdk.ConfigSection{
		Root: ni.ConfigRoot,
		Data: deferralJSON(t, map[string]any{ni.ConfigRoot: network}),
	})
}

func deferralPlugin(t *testing.T, defaultSpec deferralSpec, named map[string]deferralSpec) *ribPlugin {
	t.Helper()
	rp := setupTestL3VPNPlugin(t, deferralSections(t, defaultSpec, named), &fakeL3VPNMPLSClient{}, &recordingL3VPNUpdateSink{})
	startDeferralBGP(t, rp, defaultSpec, named)
	return rp
}

// startDeferralBGP starts BGP over the configuration of the specs: it delivers
// the deferral-bound event as the daemon does, with the maxDelay of each spec.
func startDeferralBGP(t *testing.T, rp *ribPlugin, defaultSpec deferralSpec, named map[string]deferralSpec) {
	t.Helper()
	seconds := func(spec *deferralSpec) uint16 {
		if spec.maxDelay == "" {
			return 0
		}
		value, err := strconv.ParseUint(spec.maxDelay, 10, 16)
		require.NoError(t, err)
		return uint16(value)
	}
	event := bgpevents.DeferralBound{Instances: []bgpevents.InstanceDeferralBound{{Seconds: seconds(&defaultSpec)}}}
	for name := range named {
		spec := named[name]
		event.Instances = append(event.Instances, bgpevents.InstanceDeferralBound{NetworkInstance: name, Seconds: seconds(&spec)})
	}
	payload, err := json.Marshal(event)
	require.NoError(t, err)
	delivered, err := json.Marshal(rpc.EventEnvelope{
		Namespace: bgpevents.Namespace, Event: bgpevents.EventDeferralBound, Payload: payload,
	})
	require.NoError(t, err)
	rp.dispatchText(string(delivered))
}

func deferralManager(t *testing.T, rp *ribPlugin, instance string) *RIBManager {
	t.Helper()
	mgr, ok := rp.ribForInstance(instance)
	require.True(t, ok, "RIB of instance %q", instance)
	return mgr
}

// deferralTable returns the Loc-RIB of one route table with a connected route
// over cover, and removes the BGP routes of prefixes when the test ends.
func deferralTable(t *testing.T, table uint32, cover netip.Prefix, prefixes ...netip.Prefix) *locrib.RIB {
	t.Helper()
	loc, err := locrib.DefaultTables().Table(table)
	require.NoError(t, err)
	connected := redistevents.RegisterProtocol("connected")
	loc.Insert(family.IPv4Unicast, cover, locrib.Path{Source: connected, Interface: "deferral0", Metric: 10})
	t.Cleanup(func() {
		loc.Remove(family.IPv4Unicast, cover, connected, 0)
		for _, prefix := range prefixes {
			loc.Remove(family.IPv4Unicast, prefix, bgpProtocolID, ribevents.LocRIBInstanceBest)
			loc.Remove(family.IPv4Unicast, prefix, bgpProtocolID, ribevents.LocRIBInstanceVPNImport)
		}
	})
	return loc
}

func hasIPv4Route(loc *locrib.RIB, prefix netip.Prefix) bool {
	_, found := loc.Best(family.IPv4Unicast, prefix)
	return found
}

func deferralPeerUp(rp *ribPlugin, instance string, owner uint64, peer netip.Addr) {
	rp.dispatchStructured(&rpc.StructuredEvent{
		NetworkInstance: instance, EventType: rpc.EventKindState, PeerOwner: owner,
		DestinationSession: 100 + owner, PeerAddress: peer.String(), State: rpc.SessionStateUp,
	})
}

// TestSelectionDeferralEmitsFamilyCompleteBeforeAllComplete proves that every
// released family is announced once, after its reselection, and before the
// completion of the whole instance.
//
// VALIDATES: child 1 AC-2: a dirty family's event follows its reselection, a
// family with no route is announced on its End-of-RIB while another one is
// deferred, and the timer announces each family that was left.
//
// PREVENTS: the stale routes of a finished family staying until the slowest
// family ends, or being removed before the fresh ones are in the Loc-RIB.
func TestSelectionDeferralEmitsFamilyCompleteBeforeAllComplete(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.1")
	hop := netip.MustParseAddr("198.51.100.1")
	prefix := netip.MustParsePrefix("10.99.0.0/24")

	start := func(t *testing.T) (*RIBManager, *selectionLog, *sim.FakeClock, *bool) {
		t.Helper()
		log := newSelectionLog(t)
		clk := sim.NewFakeClock(time.Unix(1_700_000_000, 0))
		r := newTestRIBManager(t)
		r.deferClk = clk
		loc := electionFixtureLocRIB(t, r, hop)
		t.Cleanup(r.selectionDefer.stop)
		freshAtEvent := false
		log.onFamily = func(event *ribevents.FamilySelectionCompleteEvent) {
			if event.Family == family.IPv4Unicast {
				freshAtEvent = hasIPv4Route(loc, prefix)
			}
		}
		cfg, _, err := parseRIBConfig([]sdk.ConfigSection{{
			Root: configRootBGP,
			Data: deferralJSON(t, map[string]any{"bgp": deferralBGP(&deferralSpec{maxDelay: "60", peer: peer.String()})}),
		}})
		require.NoError(t, err)
		require.NoError(t, r.installConfig(cfg, false))
		r.armSelectionDeferral(60 * time.Second)
		require.Equal(t, []string{"deferred default 1m30s"}, log.take())

		r.selectionDefer.onPeerNegotiated(1, peer, true, false,
			[]family.Family{family.IPv4Unicast, family.IPv4Multicast, family.IPv6Unicast})
		r.peerMeta[1] = &peerMetadata{Address: peer, PeerASN: 65001, LocalASN: 65000}
		ctxID, _ := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
		feedReceived(r, 1, peer, ctxID, makeIPv4UpdateWithMED(hop.As4(), 100, 10, []byte{24, 10, 99, 0}))
		require.False(t, hasIPv4Route(loc, prefix), "the route must wait for the release")
		require.Empty(t, log.snapshot())
		return r, log, clk, &freshAtEvent
	}

	t.Run("End-of-RIB", func(t *testing.T) {
		r, log, _, freshAtEvent := start(t)

		r.selectionDefer.onPeerEOR(1, peer, family.IPv4Unicast)
		awaitReleases(t, &r.selectionDefer)
		assert.Equal(t, []string{"family default ipv4/unicast"}, log.take())
		assert.True(t, *freshAtEvent, "the selected route must be in the Loc-RIB when its family is announced")

		r.selectionDefer.onPeerEOR(1, peer, family.IPv4Multicast)
		awaitReleases(t, &r.selectionDefer)
		assert.Equal(t, []string{"family default ipv4/multicast"}, log.take(),
			"a family with no route is announced while IPv6 is still deferred")

		r.selectionDefer.onPeerEOR(1, peer, family.IPv6Unicast)
		awaitReleases(t, &r.selectionDefer)
		assert.Equal(t, []string{"family default ipv6/unicast", "complete default"}, log.take())
	})

	t.Run("timer", func(t *testing.T) {
		_, log, clk, freshAtEvent := start(t)

		clk.Add(60 * time.Second)
		lines := log.take()
		require.Len(t, lines, 4)
		assert.ElementsMatch(t, []string{
			"family default ipv4/unicast", "family default ipv4/multicast", "family default ipv6/unicast",
		}, lines[:3])
		assert.Equal(t, "complete default", lines[3])
		assert.True(t, *freshAtEvent, "the selected route must be in the Loc-RIB when its family is announced")
	})
}

// TestSelectionCompleteWaitsForEveryRunningReselection proves that the timer
// cannot announce the end of the hold while another goroutine still reselects a
// family that its End-of-RIB released.
//
// VALIDATES: the completion follows the last reselection, whoever runs it.
//
// PREVENTS: the daemon removing the retained routes of a family whose fresh
// routes are not published yet.
func TestSelectionCompleteWaitsForEveryRunningReselection(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.1")
	clk := sim.NewFakeClock(time.Unix(1_700_000_000, 0))
	reselecting := make(chan struct{})
	resume := make(chan struct{})
	completed := make(chan struct{}, 1)

	var d selectionDeferral
	require.True(t, d.arm(clk, 60*time.Second, []netip.Addr{peer}, func(fam family.Family) {
		if fam == family.IPv4Unicast {
			close(reselecting)
			<-resume
		}
	}, func() { completed <- struct{}{} }))
	d.onPeerNegotiated(1, peer, true, false, []family.Family{family.IPv4Unicast, family.IPv6Unicast})
	require.True(t, d.isDeferred(family.IPv4Unicast))

	d.onPeerEOR(1, peer, family.IPv4Unicast)
	released := make(chan struct{})
	go func() {
		defer close(released)
		clk.Add(time.Nanosecond) // Runs the release of the End-of-RIB (settleOwed).
	}()
	<-reselecting

	clk.Add(60 * time.Second)
	assert.Empty(t, completed, "the hold must not complete while IPv4 is still being reselected")

	close(resume)
	<-released
	assert.Len(t, completed, 1, "the last reselection completes the hold")
}

// TestNoElectionWhileFamilyIsDeferred proves that no door reaches an election
// of a deferred family.
//
// VALIDATES: child 1 AC-20: while ipv4/unicast is deferred in blue, (a) a route
// blue imports from the default instance, (b) a VPN route with a matching route
// target, (c) a change of the default table and (d) a next-hop cost change
// elect nothing there, and the release elects all of those prefixes.
//
// PREVENTS: RFC 4724 Section 4.1 broken by an import: a route selected and
// installed before the End-of-RIB of the peers.
func TestNoElectionWhileFamilyIsDeferred(t *testing.T) {
	const blueTable = uint32(1081)
	peerDefault := netip.MustParseAddr("192.0.2.10")
	peerBlue := netip.MustParseAddr("192.0.2.11")
	hopDefault := netip.MustParseAddr("198.51.181.1")
	hopBlue := netip.MustParseAddr("198.51.182.1")
	leaked := netip.MustParsePrefix("10.181.0.0/24")
	imported := netip.MustParsePrefix("10.182.0.0/24")
	own := netip.MustParsePrefix("10.183.0.0/24")

	newSelectionLog(t)
	locDefault := deferralTable(t, ni.DefaultTableID, netip.MustParsePrefix("198.51.181.0/24"), leaked)
	locBlue := deferralTable(t, blueTable, netip.MustParsePrefix("198.51.182.0/24"), leaked, imported, own)
	rp := deferralPlugin(t, deferralSpec{}, map[string]deferralSpec{
		"blue": {
			table: blueTable, bgp: true, maxDelay: "3600", peer: peerBlue.String(),
			importFrom: ni.DefaultName, importRT: []string{"65000:181"},
		},
	})
	blue := deferralManager(t, rp, "blue")
	blue.selectionDefer.onPeerNegotiated(1, peerBlue, true, false, []family.Family{family.IPv4Unicast})
	deferralPeerUp(rp, "", 1, peerDefault)
	deferralPeerUp(rp, "blue", 2, peerBlue)

	rp.dispatchStructured(vrfLeakUpdateEvent(t, "", 1, 1, peerDefault, hopDefault, leaked))
	require.True(t, hasIPv4Route(locDefault, leaked), "the default instance defers nothing and elects at once")
	assert.False(t, hasIPv4Route(locBlue, leaked), "(a) an imported route was elected in a deferred family")

	vpnUpdate := vpnUpdateEvent(t, 1, 2, peerDefault, hopDefault, "65001:181", 181, imported, 100, []string{"65000:181"})
	vpnUpdate.ConnectionID = 51 // the connection of vrfLeakUpdateEvent: bgp-rib drops an UPDATE of another one
	rp.dispatchStructured(vpnUpdate)
	blue.peerMu.RLock()
	stored := blue.vpnImportedPrefixesLocked(family.IPv4Unicast)
	blue.peerMu.RUnlock()
	require.Contains(t, stored, imported, "blue must hold the VPN import, or (b) and (c) prove nothing")
	assert.False(t, hasIPv4Route(locBlue, imported), "(b) a VPN import was elected in a deferred family")

	ctrl := rp.l3vpnController(false)
	require.NotNil(t, ctrl)
	ctrl.reevaluateDefaultTableBGPVRFImports()
	assert.False(t, hasIPv4Route(locBlue, imported), "(c) a change of the default table elected in a deferred family")

	rp.dispatchStructured(vrfLeakUpdateEvent(t, "blue", 2, 1, peerBlue, hopBlue, own))
	blue.reselectAIGPRoutes()
	assert.False(t, hasIPv4Route(locBlue, own), "(d) a cost change elected in a deferred family")
	assert.False(t, hasIPv4Route(locBlue, leaked), "(d) a cost change elected an import in a deferred family")

	blue.selectionDefer.onPeerEOR(1, peerBlue, family.IPv4Unicast)
	awaitReleases(t, &blue.selectionDefer)
	assert.True(t, hasIPv4Route(locBlue, own), "the release must elect the routes of the peers")
	assert.True(t, hasIPv4Route(locBlue, leaked), "the release must elect the routes imported from an instance")
	assert.True(t, hasIPv4Route(locBlue, imported), "the release must elect the routes imported by route target")
}

// TestFedInstanceCompletesAfterItsFeeders proves the completion rule: an
// instance is complete when it and each instance that feeds it have released.
//
// VALIDATES: child 1 AC-22, and AC-17 (d) for an instance with no bgp block.
//
// PREVENTS: the retained routes an instance imported being removed when its own
// peers are done, and coming back when the instance it imports from is done.
func TestFedInstanceCompletesAfterItsFeeders(t *testing.T) {
	peerDefault := netip.MustParseAddr("192.0.2.20")
	peerBlue := netip.MustParseAddr("192.0.2.21")
	hop := netip.MustParseAddr("198.51.191.1")
	cover := netip.MustParsePrefix("198.51.191.0/24")

	t.Run("import from an instance", func(t *testing.T) {
		const blueTable = uint32(1091)
		prefix := netip.MustParsePrefix("10.191.0.0/24")
		log := newSelectionLog(t)
		deferralTable(t, ni.DefaultTableID, cover, prefix)
		locBlue := deferralTable(t, blueTable, netip.MustParsePrefix("198.51.192.0/24"), prefix)
		freshAtEvent := false
		log.onFamily = func(event *ribevents.FamilySelectionCompleteEvent) {
			if event.NetworkInstance == "blue" {
				freshAtEvent = hasIPv4Route(locBlue, prefix)
			}
		}
		rp := deferralPlugin(t, deferralSpec{maxDelay: "120", peer: peerDefault.String()}, map[string]deferralSpec{
			"blue": {table: blueTable, bgp: true, maxDelay: "30", peer: peerBlue.String(), importFrom: ni.DefaultName},
		})
		assert.ElementsMatch(t, []string{"deferred default 2m30s", "deferred blue 2m30s"}, log.take(),
			"blue can wait as long as the instance that feeds it")
		main := deferralManager(t, rp, "")
		blue := deferralManager(t, rp, "blue")
		main.selectionDefer.onPeerNegotiated(1, peerDefault, true, false, []family.Family{family.IPv4Unicast, family.IPv6Unicast})
		blue.selectionDefer.onPeerNegotiated(1, peerBlue, true, false, []family.Family{family.IPv4Unicast})
		deferralPeerUp(rp, "", 1, peerDefault)
		rp.dispatchStructured(vrfLeakUpdateEvent(t, "", 1, 1, peerDefault, hop, prefix))

		blue.selectionDefer.onPeerEOR(1, peerBlue, family.IPv4Unicast)
		awaitReleases(t, &blue.selectionDefer)
		require.False(t, blue.selectionDefer.isHolding())
		assert.Empty(t, log.take(), "blue must wait for the default instance")

		main.selectionDefer.onPeerEOR(1, peerDefault, family.IPv4Unicast)
		awaitReleases(t, &main.selectionDefer)
		assert.ElementsMatch(t, []string{"family default ipv4/unicast", "family blue ipv4/unicast"}, log.take())
		assert.True(t, freshAtEvent, "the imported route must be in the table of blue when its family is announced")

		main.selectionDefer.onPeerEOR(1, peerDefault, family.IPv6Unicast)
		awaitReleases(t, &main.selectionDefer)
		lines := log.take()
		require.Len(t, lines, 3)
		assert.Equal(t, "family default ipv6/unicast", lines[0])
		assert.ElementsMatch(t, []string{"complete default", "complete blue"}, lines[1:])
	})

	t.Run("two instances that feed each other", func(t *testing.T) {
		log := newSelectionLog(t)
		rp := deferralPlugin(t, deferralSpec{maxDelay: "120", peer: peerDefault.String(), importFrom: "blue"}, map[string]deferralSpec{
			"blue": {table: 1092, bgp: true, maxDelay: "120", peer: peerBlue.String(), importFrom: ni.DefaultName},
		})
		log.take()
		main := deferralManager(t, rp, "")
		blue := deferralManager(t, rp, "blue")
		main.selectionDefer.onPeerNegotiated(1, peerDefault, true, false, []family.Family{family.IPv4Unicast})
		blue.selectionDefer.onPeerNegotiated(1, peerBlue, true, false, []family.Family{family.IPv4Unicast})

		blue.selectionDefer.onPeerEOR(1, peerBlue, family.IPv4Unicast)
		awaitReleases(t, &blue.selectionDefer)
		assert.Empty(t, log.take())
		main.selectionDefer.onPeerEOR(1, peerDefault, family.IPv4Unicast)
		awaitReleases(t, &main.selectionDefer)
		assert.ElementsMatch(t, []string{
			"family default ipv4/unicast", "family blue ipv4/unicast", "complete default", "complete blue",
		}, log.take())
	})

	t.Run("import by route target with no bgp block", func(t *testing.T) {
		const greenTable = uint32(1093)
		prefix := netip.MustParsePrefix("10.193.0.0/24")
		log := newSelectionLog(t)
		deferralTable(t, ni.DefaultTableID, cover)
		locGreen := deferralTable(t, greenTable, netip.MustParsePrefix("198.51.193.0/24"), prefix)
		freshAtEvent := false
		log.onFamily = func(event *ribevents.FamilySelectionCompleteEvent) {
			if event.NetworkInstance == "green" {
				freshAtEvent = hasIPv4Route(locGreen, prefix)
			}
		}
		rp := deferralPlugin(t, deferralSpec{maxDelay: "120", peer: peerDefault.String()}, map[string]deferralSpec{
			"green": {table: greenTable, importRT: []string{"65000:193"}},
		})
		assert.ElementsMatch(t, []string{"deferred default 2m30s", "deferred green 2m30s"}, log.take())
		main := deferralManager(t, rp, "")
		main.selectionDefer.onPeerNegotiated(1, peerDefault, true, false, []family.Family{ipv4VPN})
		deferralPeerUp(rp, "", 1, peerDefault)
		rp.dispatchStructured(vpnUpdateEvent(t, 1, 1, peerDefault, hop, "65001:193", 193, prefix, 100, []string{"65000:193"}))
		assert.Empty(t, log.take(), "green must wait for the VPN family of the default instance")

		main.selectionDefer.onPeerEOR(1, peerDefault, ipv4VPN)
		awaitReleases(t, &main.selectionDefer)
		lines := log.take()
		assert.ElementsMatch(t, []string{
			"family default " + ipv4VPN.String(), "family green ipv4/unicast", "complete default", "complete green",
		}, lines)
		assert.Less(t, slices.Index(lines, "family green ipv4/unicast"), slices.Index(lines, "complete green"))
		assert.True(t, freshAtEvent, "the imported route must be in the table of green when its family is announced")
	})

	t.Run("import from an instance that imports by route target", func(t *testing.T) {
		const blueTable, greenTable = uint32(1096), uint32(1097)
		prefix := netip.MustParsePrefix("10.196.0.0/24")
		log := newSelectionLog(t)
		deferralTable(t, ni.DefaultTableID, cover)
		// An import rule resolves a next hop in the table of its source, so blue
		// reaches the VPN next hop too.
		deferralTable(t, blueTable, cover, prefix)
		locGreen := deferralTable(t, greenTable, netip.MustParsePrefix("198.51.197.0/24"), prefix)
		freshAtEvent := false
		log.onFamily = func(event *ribevents.FamilySelectionCompleteEvent) {
			if event.NetworkInstance == "green" {
				freshAtEvent = hasIPv4Route(locGreen, prefix)
			}
		}
		rp := deferralPlugin(t, deferralSpec{maxDelay: "120", peer: peerDefault.String()}, map[string]deferralSpec{
			"blue":  {table: blueTable, bgp: true, importRT: []string{"65000:196"}},
			"green": {table: greenTable, bgp: true, importFrom: "blue"},
		})
		assert.ElementsMatch(t, []string{"deferred default 2m30s", "deferred blue 2m30s", "deferred green 2m30s"}, log.take(),
			"green waits for the default instance, whose VPN routes reach it through blue")
		main := deferralManager(t, rp, "")
		main.selectionDefer.onPeerNegotiated(1, peerDefault, true, false, []family.Family{ipv4VPN})
		deferralPeerUp(rp, "", 1, peerDefault)
		rp.dispatchStructured(vpnUpdateEvent(t, 1, 1, peerDefault, hop, "65001:196", 196, prefix, 100, []string{"65000:196"}))
		assert.Empty(t, log.take(), "green must wait for the VPN family of the default instance")

		main.selectionDefer.onPeerEOR(1, peerDefault, ipv4VPN)
		awaitReleases(t, &main.selectionDefer)
		assert.Contains(t, log.take(), "family green ipv4/unicast")
		assert.True(t, freshAtEvent, "the route passed on by blue must be in the table of green when its family is announced")
	})
}

// TestInstanceThatWaitsForNothingCompletesAtOnce proves that an instance which
// defers nothing and which nothing that defers feeds is complete at once, with
// no selection-deferred event, while another instance waits.
//
// VALIDATES: the second half of the completion rule. The same rule read from
// the deferral-bound event is TestZeroBoundInstanceCompletesItself.
//
// PREVENTS: a retained route of that instance holding back an IGP route until
// the timer of BGP's start hook.
func TestInstanceThatWaitsForNothingCompletesAtOnce(t *testing.T) {
	log := newSelectionLog(t)
	rp := deferralPlugin(t, deferralSpec{}, map[string]deferralSpec{
		"blue": {table: 1094, bgp: true, maxDelay: "120", peer: "192.0.2.31"},
		"red":  {table: 1095},
	})
	assert.ElementsMatch(t, []string{"deferred blue 2m30s", "complete default", "complete red"}, log.take())
	require.True(t, deferralManager(t, rp, "blue").selectionDefer.isHolding())
	assert.Equal(t, 150*time.Second, ribevents.ActiveSelectionDeferralInInstance("blue"))
	assert.Zero(t, ribevents.ActiveSelectionDeferralInInstance("red"))
}

// TestSelectionDeferralArmsAgainWhenBGPReturns proves that the hold is armed
// once for each start of BGP: not again by a reload, and again when the bgp
// block of the default instance was removed and added in one bgp-rib process.
//
// VALIDATES: RFC 4724 Section 4.1 applies to the second start of BGP too.
//
// PREVENTS: a BGP that was removed and added again selecting its routes before
// the End-of-RIB of its peers, because the first hold had ended.
func TestSelectionDeferralArmsAgainWhenBGPReturns(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.41")
	log := newSelectionLog(t)
	spec := deferralSpec{maxDelay: "120", peer: peer.String()}
	rp := deferralPlugin(t, spec, nil)
	main := deferralManager(t, rp, "")
	install := func(sections []sdk.ConfigSection) {
		t.Helper()
		cfg, read, err := parseRIBPluginConfigSections(unconfiguredPluginRIB(), sections)
		require.NoError(t, err)
		require.True(t, read)
		require.NoError(t, rp.installConfig(cfg))
	}
	converge := func() {
		t.Helper()
		main.selectionDefer.onPeerNegotiated(1, peer, true, false, []family.Family{family.IPv4Unicast})
		main.selectionDefer.onPeerEOR(1, peer, family.IPv4Unicast)
		awaitReleases(t, &main.selectionDefer)
	}
	whole := []string{"deferred default 2m30s", "family default ipv4/unicast", "complete default"}
	converge()
	require.Equal(t, whole, log.take())

	install(deferralSections(t, spec, nil))
	require.False(t, main.selectionDefer.isHolding(), "a reload must not arm the hold again")
	require.Empty(t, log.take())

	install([]sdk.ConfigSection{{Root: configRootBGP, Data: "{}"}})
	require.Empty(t, log.take())
	install(deferralSections(t, spec, nil))
	startDeferralBGP(t, rp, spec, nil)
	require.True(t, main.selectionDefer.isHolding(), "BGP that returns must defer again")
	converge()
	assert.Equal(t, whole, log.take())

	// BGP removed while the hold runs: the wait of the instance ends.
	install([]sdk.ConfigSection{{Root: configRootBGP, Data: "{}"}})
	install(deferralSections(t, spec, nil))
	startDeferralBGP(t, rp, spec, nil)
	require.Equal(t, []string{"deferred default 2m30s"}, log.take())
	install([]sdk.ConfigSection{{Root: configRootBGP, Data: "{}"}})
	assert.False(t, main.selectionDefer.isHolding())
	assert.Equal(t, []string{"complete default"}, log.take())
}
