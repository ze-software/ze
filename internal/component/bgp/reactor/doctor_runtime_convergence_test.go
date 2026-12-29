// Design: docs/architecture/doctor-and-health-checks.md -- failures reported by the running BGP reactor
package reactor

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/gtsm"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: an address still required by a configured passive peer names
// the bind failure, even though no Listener was created for the endpoint.
func TestBGPRuntimeListenerDown(t *testing.T) {
	r := newIfaceTestReactor(t)
	settings := startWindowPeer("127.0.0.2", r.config.Port)
	require.NoError(t, r.AddPeer(settings))
	r.SetListenerFactory(startupFailingListenerFactory{err: refusedBind(syscall.EADDRINUSE)})
	r.mu.Lock()
	r.listenersStarted = true
	err := r.startListenerForAddressPort(settings.LocalAddress, int(settings.LocalPort))
	r.mu.Unlock()
	require.ErrorIs(t, err, syscall.EADDRINUSE)
	snapshot := r.doctorSnapshot()
	row, ok := findingNaming(bgpRuntimeFindings(&snapshot), "doctor-bgp-listener-down", startWindowEndpoint(r.config.Port))
	require.True(t, ok)
	assert.Equal(t, diagnostic.SeverityError, row.Severity)
	assert.Contains(t, row.Message, "address already in use")
	portCheck := "sudo ss -ltnp 'sport = :" + strconv.Itoa(r.config.Port) + "'"
	assert.Contains(t, row.Message, portCheck)
	assert.Equal(t, "ze show log recent | limit component bgp", row.Fix)
	assert.ErrorContains(t, err, "\nfix: "+portCheck)

	r.SetListenerFactory(network.RealListenerFactory{})
	r.mu.Lock()
	err = r.startListenerForAddressPort(settings.LocalAddress, int(settings.LocalPort))
	r.mu.Unlock()
	require.NoError(t, err)
	snapshot = r.doctorSnapshot()
	_, ok = findingNaming(bgpRuntimeFindings(&snapshot), "doctor-bgp-listener-down", "")
	require.False(t, ok, "the kernel accepted the replacement socket")

	active := barrierTestPeer("127.0.0.23")
	active.Connection = ConnectionActive
	active.LocalAddress = netip.MustParseAddr("127.0.0.41")
	require.NoError(t, r.AddPeer(active))
	auto := barrierTestPeer("127.0.0.24")
	require.NoError(t, r.AddPeer(auto))
	snapshot = r.doctorSnapshot()
	_, ok = findingNaming(bgpRuntimeFindings(&snapshot), "doctor-bgp-listener-down", "")
	assert.False(t, ok, "dial-only and automatically selected local addresses need no listener")
}

// VALIDATES: a configured address with no listener gets the Ze interface
// inspection command before a bind attempt. After a missing-address refusal it
// gets the fix the refusal gave the operator: the setting of the peer to change.
func TestBGPRuntimeListenerNeedsLocalAddress(t *testing.T) {
	r := newIfaceTestReactor(t)
	settings := startWindowPeer("127.0.0.2", r.config.Port)
	settings.LocalAddress = netip.MustParseAddr("192.0.2.10") // an address no interface has
	require.NoError(t, r.AddPeer(settings))
	r.mu.Lock()
	r.listenersStarted = true
	r.mu.Unlock()
	endpoint := net.JoinHostPort(settings.LocalAddress.String(), strconv.Itoa(r.config.Port))
	check := func(says, fix string) {
		t.Helper()
		snapshot := r.doctorSnapshot()
		row, ok := findingNaming(bgpRuntimeFindings(&snapshot), "doctor-bgp-listener-down", endpoint)
		require.True(t, ok)
		assert.Equal(t, diagnostic.SeverityError, row.Severity)
		assert.Contains(t, row.Message, says)
		assert.Equal(t, fix, row.Fix)
	}
	check("ip address show to "+settings.LocalAddress.String(), "ze show interface")

	r.SetListenerFactory(startupFailingListenerFactory{err: refusedBind(syscall.EADDRNOTAVAIL)})
	r.mu.Lock()
	err := r.startListenerForAddressPort(settings.LocalAddress, int(settings.LocalPort))
	r.mu.Unlock()
	require.ErrorIs(t, err, syscall.EADDRNOTAVAIL)
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal)
	assert.Contains(t, refusal.Fix(), "set bgp peer "+settings.Address.String()+" connection local ip ")
	assert.ErrorContains(t, err, "\nfix: "+refusal.Fix())
	assert.Contains(t, refusal.Why(), "no interface on this host holds the address "+settings.LocalAddress.String())
	check(refusal.Why(), refusal.Fix())
}

// VALIDATES: losing the watch names the cause until the worker has subscribed
// again. A worker that has yet to start has no failed subscription.
func TestBGPRuntimeNeighborWatchStopped(t *testing.T) {
	r := New(&Config{})
	snapshot := r.doctorSnapshot()
	_, ok := findingNaming(bgpRuntimeFindings(&snapshot), "doctor-bgp-neighbor-watch-stopped", "")
	require.False(t, ok)
	r.noteNeighborWatch(neighborWatchState{status: neighborWatchStopped, err: errNeighborWatchEnded})
	snapshot = r.doctorSnapshot()
	row, ok := findingNaming(bgpRuntimeFindings(&snapshot), "doctor-bgp-neighbor-watch-stopped", errNeighborWatchEnded.Error())
	require.True(t, ok)
	assert.Equal(t, diagnostic.SeverityWarning, row.Severity)
	assert.Contains(t, row.Message, "dmesg | grep -i -e netlink -e neigh")
	assert.Equal(t, "ze show neighbor | limit family ipv6", row.Fix)
	r.noteNeighborWatch(neighborWatchState{status: neighborWatchRunning})
	snapshot = r.doctorSnapshot()
	_, ok = findingNaming(bgpRuntimeFindings(&snapshot), "doctor-bgp-neighbor-watch-stopped", "")
	assert.False(t, ok)
}

// VALIDATES: a context that was constructed but received no registry ID
// names its direction and the registry occupancy. A disconnected peer has
// no context at all and must disappear from this finding.
func TestBGPRuntimeContextExhausted(t *testing.T) {
	r := New(&Config{})
	settings := barrierTestPeer("192.0.2.41")
	require.NoError(t, r.AddPeer(settings))
	peer := peerAt(t, r, "192.0.2.41")
	peer.mu.Lock()
	peer.recvCtx = &bgpctx.EncodingContext{}
	peer.mu.Unlock()
	snapshot := r.doctorSnapshot()
	row, ok := findingNaming(bgpRuntimeFindings(&snapshot), "doctor-bgp-context-exhausted", "192.0.2.41")
	require.True(t, ok)
	assert.Equal(t, diagnostic.SeverityError, row.Severity)
	assert.Contains(t, row.Message, "receive")
	assert.Contains(t, row.Message, strconv.Itoa(bgpctx.Registry.Count()))
	assert.Contains(t, row.Message, "start it again after the daemon exits")
	assert.Equal(t, "ze request restart", row.Fix)
	peer.clearEncodingContexts()
	snapshot = r.doctorSnapshot()
	_, ok = findingNaming(bgpRuntimeFindings(&snapshot), "doctor-bgp-context-exhausted", "192.0.2.41")
	assert.False(t, ok)
}

// VALIDATES: a failed address watch stays visible during retry and names the
// relevant Ze inspection command and backend guidance.
func TestBGPRuntimeAddressWatchStopped(t *testing.T) {
	for _, tc := range []struct {
		name     string
		startErr error
		hostHint string
		fix      string
	}{
		{"no backend", network.ErrAddressWatchNotRegistered, "run ze on Linux", "ze show interface | summary"},
		{"subscription failed", errors.New("netlink subscription was interrupted"), "dmesg | grep -i netlink", "ze show log recent | limit component bgp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newIfaceTestReactor(t)
			table := &fakeAddressTable{startErr: tc.startErr}
			table.install(t)
			saved := waitAddressWatch
			t.Cleanup(func() { waitAddressWatch = saved })
			var waited bool
			waitAddressWatch = func(context.Context, clock.Clock, time.Duration) bool {
				waited = true
				snapshot := r.doctorSnapshot()
				row, ok := findingNaming(bgpRuntimeFindings(&snapshot), "doctor-bgp-address-watch-stopped", tc.startErr.Error())
				assert.True(t, ok)
				assert.Equal(t, diagnostic.SeverityWarning, row.Severity)
				assert.Contains(t, row.Message, tc.hostHint)
				assert.Equal(t, tc.fix, row.Fix)
				return false
			}
			changes, err := watchAddressTable(r.ctx)
			r.addressWatchWorker(r.ctx, &addressSync{r: r}, changes, err)
			require.True(t, waited)
		})
	}
}

// VALIDATES: each failed BFD start preserves the actual peer and strictness.
// A fresh BFD session clears the finding; losing its engine produces a new one.
func TestBGPRuntimeBFDUnavailable(t *testing.T) {
	for _, strict := range []bool{true, false} {
		t.Run(map[bool]string{true: "strict", false: "non-strict"}[strict], func(t *testing.T) {
			svc := &fakeBFDService{}
			p, cleanup := newBFDTestPeer(t, &BFDSettings{Enabled: true, Strict: strict}, svc)
			t.Cleanup(cleanup)
			t.Cleanup(p.stopBFDClient)
			rows := func() []diagnostic.Diagnostic {
				return bgpRuntimeFindings(&doctorSnapshot{peers: []peerDoctorSnapshot{p.doctorSnapshot()}})
			}
			check := func(cause string) {
				t.Helper()
				row, ok := findingNaming(rows(), codeDoctorBGPBFDUnavailable, p.addrString)
				require.True(t, ok, "cause %s", cause)
				assert.Contains(t, row.Message, cause)
				assert.Contains(t, row.Message, "strict")
				assert.Equal(t, "ze show bfd", row.Fix)
				want := diagnostic.SeverityWarning
				if strict {
					want = diagnostic.SeverityError
				}
				assert.Equal(t, want, row.Severity)
			}
			api.SetService(nil)
			p.startBFDClient()
			check("BFD")
			api.SetService(svc)
			svc.ensureFn = func(api.SessionRequest) (api.SessionHandle, error) {
				return nil, errors.New("profile test was removed")
			}
			p.startBFDClient()
			check("profile test was removed")
			svc.ensureFn = nil
			p.startBFDClient()
			_, ok := findingNaming(rows(), codeDoctorBGPBFDUnavailable, p.addrString)
			require.False(t, ok)
			close(svc.handle.ch)
			awaitBFDHandleCleared(t, p)
			check("stopped")
		})
	}
}

// VALIDATES: only explicitly selected families that this session did not
// negotiate need an operator action. A later negotiation clears the finding.
func TestBGPRuntimeFamilyNotNegotiated(t *testing.T) {
	p, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	fam := family.IPv6Unicast
	p.settings.Capabilities = []capability.Capability{&capability.Multiprotocol{AFI: fam.AFI, SAFI: fam.SAFI}}
	rows := func() []diagnostic.Diagnostic {
		return bgpRuntimeFindings(&doctorSnapshot{peers: []peerDoctorSnapshot{p.doctorSnapshot()}})
	}
	row, ok := findingNaming(rows(), "doctor-bgp-family-not-negotiated", p.addrString)
	require.True(t, ok)
	assert.Contains(t, row.Message, fam.String())
	assert.Equal(t, diagnostic.SeverityWarning, row.Severity)
	assert.Equal(t, "set "+peerListenOwner(p.settings)+" session family "+fam.String()+" mode disable", row.Fix)
	negotiateForwardTestFamilies(p, family.IPv4Unicast, fam)
	_, ok = findingNaming(rows(), "doctor-bgp-family-not-negotiated", p.addrString)
	assert.False(t, ok)
}

// PREVENTS: the loss of a family registration from replacing the configured
// family key in the editor command with a numeric name.
func TestBGPRuntimeFamilyNotNegotiatedKeepsConfiguredKey(t *testing.T) {
	const name = "ipv6/test-family"
	reg := family.FamilyRegistration{AFI: family.AFIIPv6, SAFI: 241, AFIName: "ipv6", SAFIName: "test-family"}
	added, err := family.RegisterFamilyBatch([]family.FamilyRegistration{reg})
	require.NoError(t, err)
	t.Cleanup(func() { family.UnregisterFamilyBatch(added) })
	p, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	require.NoError(t, parseFamiliesFromTree(map[string]any{"family": map[string]any{
		"ignore-mismatch": "true",
		name:              map[string]any{"prefix": map[string]any{"maximum": "100"}},
	}}, p.settings))
	require.True(t, p.settings.IgnoreFamilyMismatch)
	fam, accepted := p.settings.PrefixFamilies[name]
	require.True(t, accepted)

	family.UnregisterFamilyBatch(added)
	_, registered := family.LookupFamily(name)
	require.False(t, registered)
	require.NotEqual(t, name, fam.String())

	rows := bgpRuntimeFindings(&doctorSnapshot{peers: []peerDoctorSnapshot{p.doctorSnapshot()}})
	row, ok := findingNaming(rows, "doctor-bgp-family-not-negotiated", p.addrString)
	require.True(t, ok)
	assert.Equal(t, diagnostic.SeverityWarning, row.Severity)
	assert.Contains(t, row.Message, "configured family "+name+".")
	assert.Contains(t, row.Message, "Enable it on the remote peer or disable it locally.")
	assert.Equal(t, "set bgp peer 10.0.0.2 session family "+name+" mode disable", row.Fix)
}

// VALIDATES: failure to publish GTSM state points the operator to the
// existing GTSM check, which owns kernel route and firewall inspection.
func TestBGPRuntimeGTSMPublishFailure(t *testing.T) {
	sink := captureReactorLog(t)
	previous := setGTSMPeers
	t.Cleanup(func() { setGTSMPeers = previous })
	setGTSMPeers = func([]gtsm.Peer, []gtsm.Range) error {
		return errors.New("kernel route update refused")
	}
	r := New(&Config{})
	r.publishGTSMKernelState()
	assert.Contains(t, sink.String(), "code=doctor-gtsm-kernel-state")
	assert.Contains(t, sink.String(), "kernel route update refused")
	snapshot := r.doctorSnapshot()
	_, ok := findingNaming(bgpRuntimeFindings(&snapshot), "doctor-gtsm-kernel-state", "")
	assert.False(t, ok)
}
