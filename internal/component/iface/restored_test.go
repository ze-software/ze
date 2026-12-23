package iface

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

// sameProcessBackend is a fake whose VPP lost the connection and did not restart.
type sameProcessBackend struct{ *fakeBackend }

func (*sameProcessBackend) DataplaneRestarted() bool { return false }

// restartedVPP registers a vpp backend whose every load is a VPP that holds one
// NIC and nothing Ze made, which is what a restarted VPP holds. It answers the
// backend of the newest load.
func restartedVPP(t *testing.T, prepare func(load int, fb *fakeBackend) Backend) func() *fakeBackend {
	t.Helper()
	resetAddressOwners(t)
	clearOwedApply(t)
	t.Cleanup(clearRestoreFailure)
	var latest *fakeBackend
	loads := 0
	require.NoError(t, RegisterBackend(vppBackendName, func() (Backend, error) {
		loads++
		latest = &fakeBackend{ifaces: map[string]fakeIface{
			"eth0": {name: "eth0", linkType: zeTypeEthernet, mtu: 1500},
		}}
		latest.ensureMaps()
		return prepare(loads, latest), nil
	}))
	t.Cleanup(func() {
		_ = CloseBackend()
		backendsMu.Lock()
		delete(backends, vppBackendName)
		backendsMu.Unlock()
	})
	require.NoError(t, LoadBackend(vppBackendName))
	return func() *fakeBackend { return latest }
}

// restoreTestConfig has one interface of several kinds a VPP restart removes.
func restoreTestConfig() *ifaceConfig {
	cfg := tunnelTestConfig("192.0.2.9")
	cfg.Backend = vppBackendName
	cfg.Tunnel[0].MTU = 1400
	cfg.Ethernet = []ifaceEntry{{Name: "eth0", Units: []unitEntry{{Label: "v100", VLANID: 100}}}}
	cfg.Dummy = []ifaceEntry{{Name: "dum0", Units: []unitEntry{{Label: "default", Addresses: []string{"10.9.0.1/24"}}}}}
	cfg.Wireguard = []wireguardEntry{{ifaceEntry: ifaceEntry{Name: "wg0"}, Spec: WireguardSpec{Name: "wg0"}}}
	return cfg
}

func restoreWarned() bool {
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Source == reportSourceIface && warnings[i].Code == codeDoctorIfaceVPPRestore {
			return true
		}
	}
	return false
}

// TestVPPRestartPutsEveryInterfaceBack loses every interface in a VPP restart
// and reads the new VPP after the reconnect pass. Before the change that pass
// only added addresses, so the new VPP got none of these devices.
//
// VALIDATES: spec-vpp-failure-lifecycle R-5, form 2 -- the whole config is applied as at boot.
// PREVENTS: a tunnel, VLAN, loopback or WireGuard device lost until Ze restarts.
func TestVPPRestartPutsEveryInterfaceBack(t *testing.T) {
	latest := restartedVPP(t, func(_ int, fb *fakeBackend) Backend { return fb })
	cfg := restoreTestConfig()
	require.Empty(t, applyConfig(cfg, nil, GetBackend()))
	before := latest()
	var activeCfg atomic.Pointer[ifaceConfig]
	activeCfg.Store(cfg)

	reconcileOnVPPReady(&activeCfg)

	after := latest()
	require.NotSame(t, before, after)
	for _, name := range []string{"tgre0", "eth0.100", "dum0", "wg0"} {
		require.True(t, after.created[name], "%s is made again", name)
	}
	require.Equal(t, 1400, after.mtuSet["tgre0"])
	require.Equal(t, "up", after.adminSet["tgre0"])
	require.Equal(t, []string{"10.0.0.1/30"}, after.addrs["tgre0"])
	require.Equal(t, []string{"10.9.0.1/24"}, after.addrs["dum0"])
	require.Equal(t, "dum0", after.lcpPairs["dum0"])
	require.Contains(t, after.wgConfigs, "wg0")
	require.False(t, applyIsOwed())
}

// TestVPPReconnectToSameProcessMakesNothingAgain reconnects to a VPP that did
// not restart.
//
// VALIDATES: a reconnect that lost nothing applies no create.
// PREVENTS: a second loopback or tunnel beside the one VPP still has.
func TestVPPReconnectToSameProcessMakesNothingAgain(t *testing.T) {
	latest := restartedVPP(t, func(_ int, fb *fakeBackend) Backend { return &sameProcessBackend{fb} })
	cfg := restoreTestConfig()
	require.Empty(t, applyConfig(cfg, nil, GetBackend()))
	var activeCfg atomic.Pointer[ifaceConfig]
	activeCfg.Store(cfg)

	reconcileOnVPPReady(&activeCfg)

	require.Empty(t, latest().created)
	require.False(t, applyIsOwed())
}

// TestFailedRestoreIsReportedAndTheNextCommitMakesIt fails the tunnel after a
// restart, then commits the same config. Before the change the commit skipped
// the tunnel, because its spec had not changed.
//
// VALIDATES: a failed restore is logged with its fix, raised for `ze doctor`, and stays owed.
// PREVENTS: a lost tunnel that no log names and no later commit makes.
func TestFailedRestoreIsReportedAndTheNextCommitMakesIt(t *testing.T) {
	latest := restartedVPP(t, func(load int, fb *fakeBackend) Backend {
		if load == 2 {
			fb.createTunnelErr = map[string]error{"tgre0": errors.New("vpp: gre_tunnel_add_del: no such plugin")}
		}
		return fb
	})
	cfg := restoreTestConfig()
	require.Empty(t, applyConfig(cfg, nil, GetBackend()))
	var activeCfg atomic.Pointer[ifaceConfig]
	activeCfg.Store(cfg)

	restoreLog := logFrom(t, func() { reconcileOnVPPReady(&activeCfg) })

	require.Contains(t, restoreLog, "level=ERROR")
	require.Contains(t, restoreLog, "no such plugin")
	require.Contains(t, restoreLog, "fix=")
	require.True(t, restoreWarned())
	require.True(t, applyIsOwed())

	latest().createTunnelErr = nil
	require.Empty(t, applyConfig(cfg, cfg, GetBackend()))
	require.True(t, latest().created["tgre0"])
	require.False(t, restoreWarned(), "the apply that puts the interfaces back clears the finding")
}

// TestFollowDataplaneRestoredWaitsForTheInterfaces checks when a follower runs.
// Method: with an engine, the VPP event alone must not run it, and work reads a
// flag that is set just before the interface pass signals.
//
// VALIDATES: the interfaces come first, then what binds to them.
// PREVENTS: a filter applied to a tunnel that is not made yet.
func TestFollowDataplaneRestoredWaitsForTheInterfaces(t *testing.T) {
	bus := newRecordingEventBus()
	remove := addRestoringEngine()
	t.Cleanup(remove)
	var interfacesBack atomic.Bool
	ran := make(chan bool, 4)
	f := FollowDataplaneRestored(bus, func() { ran <- interfacesBack.Load() })
	t.Cleanup(f.Stop)

	_, err := bus.Emit(vppevents.Namespace, vppevents.EventReconnected, "")
	require.NoError(t, err)
	interfacesBack.Store(true)
	notifyDataplaneRestored()
	require.True(t, waitRan(t, ran), "the follower ran before the interfaces were back")

	// With no interface engine there is no pass to wait for.
	remove()
	_, err = bus.Emit(vppevents.Namespace, vppevents.EventReconnected, "")
	require.NoError(t, err)
	waitRan(t, ran)

	f.Stop()
	f.Wait()
	notifyDataplaneRestored()
	require.Empty(t, ran, "a stopped follower runs no more")
}

func waitRan(t *testing.T, ran <-chan bool) bool {
	t.Helper()
	select {
	case v := <-ran:
		return v
	case <-time.After(10 * time.Second):
		t.Fatal("the follower did not run")
		return false
	}
}
