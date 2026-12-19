// Design: docs/architecture/doctor-and-health-checks.md -- the operator sees live resource and protocol limits
package reactor

import (
	"context"
	"net"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a peer that holds no read buffer shows its actual byte budget
// during the wait, and leaves the report once it reads again.
func TestBGPRuntimeReadPaused(t *testing.T) {
	bufMuxGlobalMu.Lock()
	defer bufMuxGlobalMu.Unlock()
	const addr = "192.0.2.114"
	session, client := bufferWaitSession(t, addr, nil)
	p := NewPeer(session.settings)
	p.session = session
	rows := func() []diagnostic.Diagnostic {
		return bgpRuntimeFindings(&doctorSnapshot{peers: []peerDoctorSnapshot{p.doctorSnapshot()}})
	}
	paused := awaitReadPause(t, addr)
	release := exhaustStdReadPool(t)
	budget := bufMuxStd.mux.budget.maxBytes.Load()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = session.Run(ctx)
	}()
	defer func() {
		cancel()
		release()
		_ = client.Close()
		<-done
	}()
	paused()
	row, ok := findingNaming(rows(), "doctor-bgp-read-paused", addr)
	require.True(t, ok)
	assert.Contains(t, row.Message, strconv.FormatInt(budget, 10))
	budgetWithBlock := budget + int64(bufMuxExt.mux.blockBytes())
	wantFix := "set environment reactor forward-pool-max-bytes " + strconv.FormatInt(budgetWithBlock, 10)
	assert.Equal(t, wantFix, row.Fix)
	release()
	require.NoError(t, client.SetWriteDeadline(time.Now().Add(5*time.Second)))
	_, err := client.Write(message.PackTo(message.NewKeepalive(), nil))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		_, ok := findingNaming(rows(), "doctor-bgp-read-paused", addr)
		return !ok
	}, 5*time.Second, time.Millisecond)
}

// VALIDATES: exceeding the soft limit is visible even while delivery to a
// consumer is still in progress. Dropping below the limit clears pressure.
func TestBGPRuntimeCachePressure(t *testing.T) {
	r := New(&Config{})
	cache := newRecentUpdateCache(2)
	t.Cleanup(cache.Stop)
	r.recentUpdates = cache
	for id := uint64(1); id <= 3; id++ {
		cache.Add(newTestUpdate(id))
		cache.Activate(id, 1)
	}
	snapshot := r.doctorSnapshot()
	row, ok := findingNaming(bgpRuntimeFindings(&snapshot), codeDoctorBGPCachePressure, "")
	require.True(t, ok)
	assert.Contains(t, row.Message, "3")
	assert.Contains(t, row.Message, "2")
	assert.Equal(t, "ze show cache", row.Fix)
	require.NoError(t, cache.Ack(3, "route-reader"))
	snapshot = r.doctorSnapshot()
	_, ok = findingNaming(bgpRuntimeFindings(&snapshot), codeDoctorBGPCachePressure, "")
	assert.False(t, ok)
}

// VALIDATES: a real negotiation's effective send ceiling for a private
// family without a splitter is visible. The fix names the saved family even
// while its registration is absent. IPv4 unicast can count paths.
func TestBGPRuntimePathsLimitUnenforced(t *testing.T) {
	sink := warnSink(t)
	const name = "ipv4/doctor-uncountable"
	reg := family.FamilyRegistration{AFI: family.AFIIPv4, SAFI: 241, AFIName: "ipv4", SAFIName: "doctor-uncountable"}
	added, err := family.RegisterFamilyBatch([]family.FamilyRegistration{reg})
	require.NoError(t, err)
	t.Cleanup(func() { family.UnregisterFamilyBatch(added) })
	private, ok := family.LookupFamily(name)
	require.True(t, ok)
	require.False(t, pathsLimitEnforceable(private))
	p, _ := newInitialSyncPeer(t, true, family.IPv4Unicast, private)
	require.NoError(t, parseFamiliesFromTree(map[string]any{"family": map[string]any{
		name: map[string]any{"prefix": map[string]any{"maximum": "100"}},
	}}, p.settings))
	enc := &capability.EncodingCaps{
		PathsLimitSend: map[family.Family]uint16{private: 7, family.IPv4Unicast: 8},
		AddPathMode:    map[family.Family]capability.AddPathMode{private: capability.AddPathSend, family.IPv4Unicast: capability.AddPathSend},
	}
	negotiated := NewNegotiatedCapabilities(&capability.Negotiated{Encoding: enc})
	negotiated.families[private] = true
	negotiated.families[family.IPv4Unicast] = true
	p.negotiated.Store(negotiated)
	p.currentSession().warnPathsLimitUnenforced(enc.PathsLimitSend, enc.AddPathMode, capability.AddPathSend)
	rows := func() []diagnostic.Diagnostic {
		return bgpRuntimeFindings(&doctorSnapshot{peers: []peerDoctorSnapshot{p.doctorSnapshot()}})
	}
	const code = "doctor-bgp-paths-limit-unenforced"
	const wantFix = "set bgp peer 10.0.0.2 session family ipv4/doctor-uncountable mode disable"
	row, ok := findingNaming(rows(), code, name)
	require.True(t, ok)
	assert.Contains(t, row.Message, p.addrString)
	assert.Contains(t, row.Message, "7")
	assert.Contains(t, row.Message, "send")
	assert.Equal(t, wantFix, row.Fix)
	assert.Contains(t, sink.String(), `fix="`+wantFix+`"`)
	_, ok = findingNaming(rows(), code, family.IPv4Unicast.String())
	assert.False(t, ok)

	family.UnregisterFamilyBatch(added)
	_, ok = family.LookupFamily(name)
	require.False(t, ok)
	before := len(sink.String())
	p.currentSession().warnPathsLimitUnenforced(enc.PathsLimitSend, enc.AddPathMode, capability.AddPathSend)
	row, ok = findingNaming(rows(), code, p.addrString)
	require.True(t, ok)
	assert.Contains(t, row.Message, name)
	assert.Equal(t, wantFix, row.Fix)
	assert.Contains(t, sink.String()[before:], `fix="`+wantFix+`"`)
}

// VALIDATES: reaching an explicit stop limit after capture opened reports the
// configured peer and size cause. Merely having an open capture is healthy.
func TestBGPRuntimeCaptureStopped(t *testing.T) {
	for _, tc := range []struct {
		name string
		peer string
		fix  string
	}{
		{"address", "", "set bgp peer 192.0.2.1 capture on-limit rotate"},
		{"name", "route-capture", "set bgp peer route-capture capture on-limit rotate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := testCapturePeer(t.TempDir())
			settings.Name = tc.peer
			settings.Capture.OnLimit = CaptureLimitStop
			p := NewPeer(settings)
			session := NewSession(settings)
			p.session = session
			c, err := newSessionCapture(settings, false, nil)
			require.NoError(t, err)
			session.captureWriter = c
			rows := func() []diagnostic.Diagnostic {
				return bgpRuntimeFindings(&doctorSnapshot{peers: []peerDoctorSnapshot{p.doctorSnapshot()}})
			}
			_, ok := findingNaming(rows(), "doctor-bgp-capture-stopped", p.addrString)
			require.False(t, ok)
			// The caller owns the writer until its goroutine starts, so drive
			// one event synchronously to avoid polling for file activity.
			c.write(&captureItem{kind: captureKindMessage, ts: time.Now(), msgType: 2, data: make([]byte, 2*oneMiB)})
			row, ok := findingNaming(rows(), "doctor-bgp-capture-stopped", p.addrString)
			require.True(t, ok)
			assert.Contains(t, row.Message, "size")
			assert.Equal(t, tc.fix, row.Fix)
		})
	}
}

// VALIDATES: declining election for a source UPDATE when the destination
// needs the recovery provider reports that source and how to install one.
func TestBGPRuntimeRecoveryOwnerMissing(t *testing.T) {
	r, source, dest, _, _ := newSyncOrderRail(t)
	r.clock = clock.RealClock{}
	r.api = newBorrowedPluginServer(t, New(&Config{ListenAddr: "127.0.0.1:0"}))
	dest.reactor = r
	s := dest.currentSession()
	s.startRecovery(dest)
	t.Cleanup(s.joinRecovery)
	require.False(t, s.recoveryOwedFor(source))
	snapshot := r.doctorSnapshot()
	row, ok := findingNaming(bgpRuntimeFindings(&snapshot), "doctor-bgp-recovery-owner-missing", source.addrString)
	require.True(t, ok)
	assert.Contains(t, row.Message, "request bgp rib recovery")
	assert.Equal(t, "set bus endpoint rib internal bgp-rib", row.Fix)
}

// VALIDATES: the editor remedy follows the compiled command declaration. If
// no single provider can be added, doctor names the list of compiled-in plugins, or the list of
// running ones when the provider is configured already.
func TestBGPRuntimeRecoveryOwnerMissingReadsCompiledDeclarations(t *testing.T) {
	const provider = "test-route-recovery"
	const inspect = "ze show plugin list"
	for _, tt := range []struct {
		name      string
		providers []string
		endpoints []PluginConfig
		fix       string
	}{
		{name: "no provider", fix: inspect},
		{name: "one provider", providers: []string{provider}, fix: "set bus endpoint rib internal " + provider},
		{name: "two providers", providers: []string{provider, "test-other-recovery"}, fix: inspect},
		{
			name:      "provider already configured under another name",
			providers: []string{provider},
			endpoints: []PluginConfig{{Name: "routes", CompiledPlugin: provider}},
			fix:       "ze show system subsystem list",
		},
		{
			name:      "preferred endpoint occupied by an unrelated process",
			providers: []string{provider},
			endpoints: []PluginConfig{{Name: "rib", Run: "other-program"}},
			fix:       "set bus endpoint rib-2 internal " + provider,
		},
		{
			name:      "foreign endpoint named for the provider",
			providers: []string{provider},
			endpoints: []PluginConfig{{Name: provider, Run: "other-program"}},
			fix:       "set bus endpoint rib internal " + provider,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			previous := registry.Snapshot()
			registry.Reset()
			t.Cleanup(func() { registry.Restore(previous) })
			for _, name := range tt.providers {
				require.NoError(t, registry.Register(registry.Registration{
					Name:        name,
					Description: "Test provider of the source recovery command",
					RunEngine:   func(net.Conn) int { return 0 },
					CLIHandler:  func([]string) int { return 0 },
					Commands:    []rpc.CommandDecl{{Name: recoveryCommandName}},
				}))
			}
			r := &Reactor{config: &Config{Plugins: tt.endpoints}, peers: make(map[netip.AddrPort]*Peer)}
			hasMiss := []string{"192.0.2.33", "192.0.2.34"}
			for _, address := range hasMiss {
				source := NewPeer(NewPeerSettings(mustParseAddr(address), 65000, 65001, 0x01010101))
				source.recoveryProviderMiss.Store(true)
				r.peers[source.settings.PeerKey()] = source
			}
			healthy := NewPeer(NewPeerSettings(mustParseAddr("192.0.2.35"), 65000, 65001, 0x01010101))
			r.peers[healthy.settings.PeerKey()] = healthy
			r.mu.RLock()
			rows := r.recoveryOwnerFindings(nil)
			r.mu.RUnlock()
			require.Len(t, rows, len(hasMiss))
			for _, address := range hasMiss {
				row, ok := findingNaming(rows, codeDoctorBGPRecoveryOwnerMissing, address)
				require.True(t, ok)
				assert.Contains(t, row.Message, "No endpoint owns "+recoveryCommandName+".")
				assert.Equal(t, tt.fix, row.Fix)
			}
		})
	}
}

// VALIDATES: losing an API-ready signal names the stalled endpoint. The
// affected-peer list comes from an End-of-RIB that reached the wire.
func TestBGPRuntimePluginsNotReady(t *testing.T) {
	r := New(&Config{Plugins: []PluginConfig{{Name: "edge-routes", CompiledPlugin: "bgp-rib"}}})
	r.SetAPIProcessCount(1)
	r.apiTimeout = time.Nanosecond
	r.WaitForAPIReady()
	p, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	p.reactor = r
	r.peers[p.settings.PeerKey()] = p
	rows := func() []diagnostic.Diagnostic {
		snapshot := r.doctorSnapshot()
		return bgpRuntimeFindings(&snapshot)
	}
	before, _ := findingNaming(rows(), "doctor-bgp-plugins-not-ready", "edge-routes")
	assert.NotContains(t, before.Message, p.addrString)
	p.runInitialSyncNow()
	require.Equal(t, eorWire(family.IPv4Unicast), conn.written())
	row, ok := findingNaming(rows(), "doctor-bgp-plugins-not-ready", "edge-routes")
	require.True(t, ok)
	assert.Contains(t, row.Message, p.addrString)
	assert.Equal(t, diagnostic.SeverityError, row.Severity)
	assert.Equal(t, "ze show system subsystem list", row.Fix)
}

// VALIDATES: an owner already installed but denied its source's UPDATEs is
// repaired at the participant that denied delivery. A new grant clears the
// report before another withdrawal is needed.
func TestBGPRuntimeRecoveryOwnerGrant(t *testing.T) {
	rail := newOwedRail(t)
	r, source, dest := rail.r, rail.source, rail.destination
	s := dest.currentSession()
	command := r.api.Dispatcher().Registry().Lookup(recoveryCommandName)
	name := command.Process.Name()
	endpoint := testBusEndpointAll(name)
	endpoint.OwnBlock.Receive = plugin.BusDirectionBlock{AllowPresent: true, Allow: []string{"bgp:state"}}
	publishTestBusGraph(t, r, endpoint)
	require.False(t, s.recoveryOwedFor(source))
	snapshot := r.doctorSnapshot()
	const code = "doctor-bgp-recovery-owner-missing"
	row, ok := findingNaming(bgpRuntimeFindings(&snapshot), code, source.addrString)
	require.True(t, ok)
	assert.Contains(t, row.Message, name)
	assert.Contains(t, row.Fix, "set bus endpoint "+name)
	assert.Contains(t, row.Fix, "receive allow bgp:update")
	endpoint.OwnBlock.Receive.Allow = append(endpoint.OwnBlock.Receive.Allow, "bgp:update")
	publishTestBusGraph(t, r, endpoint)
	snapshot = r.doctorSnapshot()
	_, ok = findingNaming(bgpRuntimeFindings(&snapshot), code, source.addrString)
	assert.False(t, ok)
	require.True(t, s.recoveryOwedFor(source))
}

// VALIDATES: a refused peer-up names only the missing plugin. A marker that
// failed to reach the socket cannot name the peer as having sent one, and
// a late acknowledgement clears the standing finding.
func TestBGPRuntimePeerUpReadinessRecovery(t *testing.T) {
	r := New(&Config{})
	p, conn := newInitialSyncPeer(t, false, family.IPv4Unicast)
	r.peers[p.settings.PeerKey()] = p
	p.reactor = r
	receipt := establishedPeerInfo(p).PeerUpReceipt
	receipt.ExpectPeerUp("ready")
	receipt.ExpectPeerUp("late")
	receipt.AcknowledgePeerUp("ready")
	receipt.PeerUpRefused()
	p.runInitialSyncNow()
	require.Empty(t, conn.written())
	snapshot := r.doctorSnapshot()
	row, ok := findingNaming(bgpRuntimeFindings(&snapshot), "doctor-bgp-plugins-not-ready", "late")
	require.True(t, ok)
	assert.NotContains(t, row.Message, p.addrString)
	_, ok = findingNaming(bgpRuntimeFindings(&snapshot), "doctor-bgp-plugins-not-ready", "ready")
	assert.False(t, ok)
	receipt.AcknowledgePeerUp("late")
	snapshot = r.doctorSnapshot()
	_, ok = findingNaming(bgpRuntimeFindings(&snapshot), "doctor-bgp-plugins-not-ready", "")
	assert.False(t, ok)
}
