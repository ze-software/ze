package iface

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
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
	cfg.Wireguard = []wireguardEntry{{Name: "wg0", Spec: WireguardSpec{Name: "wg0"}}}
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

// TestRefusedCommitIsNotPutBackAfterVPPRestart runs the engine. The interface part of a commit
// succeeds, another part fails, and VPP is lost around the undo that this asks for. Method: once
// Ze is connected again, VPP is read, and once more after a restart, which shows the config that
// Ze takes for the running one.
//
// VALIDATES: AC-18 (e) and (f) of spec-vpp-reply-deadline-iface-fib-static -- VPP then holds the
// earlier config and nothing of the refused one, a new process and the same process alike.
// PREVENTS: a refused commit that comes back with the next restart of VPP, and a loopback of it
// that stays because the connection came back to the same process.
//
// MUTATION: drop applied.begin from OnConfigOperationRollback in register.go, and the commits
// that a new process follows are red. Drop finishUndo there, and the last case is red.
func TestRefusedCommitIsNotPutBackAfterVPPRestart(t *testing.T) {
	const id = "refused"
	dummy := func(name, address string) string {
		return `"` + name + `":{"unit":{"default":{"ipv4":{"address":"` + address + `"}}}}`
	}
	config := func(dummies ...string) string {
		return `{"interface":{"backend":"` + vppBackendName + `","dummy":{` + strings.Join(dummies, ",") + `}}}`
	}
	for _, tt := range []struct {
		name string
		op   rpc.ConfigOperation
		// loseAt is the request of the undo that meets no connection. When it is empty, the
		// connection is gone before the undo.
		loseAt string
		// early says that VPP is back before the undo begins, and restarted that it is a new process.
		early, restarted bool
	}{
		{name: "lost before the undo, a new process", op: ifaceConfigureOperation(nil), restarted: true},
		{name: "lost during the undo, a new process", op: ifaceConfigureOperation(nil), loseAt: "delete " + refusedDummy, restarted: true},
		{name: "lost before the undo, the same process", op: ifaceConfigureOperation(nil)},
		{name: "a new process before the undo", op: ifaceConfigureOperation(nil), early: true, restarted: true},
		{name: "the same process again before the undo", op: ifaceConfigureOperation(nil), early: true},
		{name: "an operation before the configure one, the same process", op: ifaceInterfaceOperation(operationAddInterface, refusedDummy, TypeDummy)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			record := adoptions.Swap(nil)
			routesForLease.drop()
			t.Cleanup(func() { // It runs after the engine stopped.
				adoptions.Store(record)
				routesForLease.drop()
			})
			newDHCPClientRecorder(t)
			vpp := startFakeVPP(t)
			bus := &engineBus{recordingEventBus: newRecordingEventBus()}
			bridge := startEngineWith(t, bus, config(dummy("dum0", earlierAddress)))
			send := func(method string, input any) error {
				t.Helper()
				data, err := json.Marshal(input)
				require.NoError(t, err)
				return engineAnswer(bridge.SendCallback(t.Context(), method, data))
			}
			connectAgain := func(restarted bool) {
				t.Helper()
				vpp.comeBack(restarted)
				_, err := bus.Emit(vppevents.Namespace, vppevents.EventReconnected, "")
				require.NoError(t, err)
			}
			wantEarlier := func(when string) {
				t.Helper()
				require.Eventually(t, func() bool {
					held := vpp.holds()
					_, refused := held[refusedDummy]
					return !refused && slices.Equal(held["dum0"].addresses, []string{earlierAddress})
				}, engineWait, enginePoll, "%s, VPP does not hold the earlier config alone", when)
			}
			wantEarlier("after the start")

			deadline := time.Now().Add(engineWait).UnixMilli()
			require.NoError(t, send(engineVerifyMethod, rpc.ConfigVerifyInput{Sections: []rpc.ConfigSection{{
				Root: configRootInterface, Data: config(dummy("dum0", refusedAddress), dummy(refusedDummy, newAddress)),
			}}}))
			require.NoError(t, send(engineApplyMethod, rpc.ConfigOperationApplyInput{TransactionID: id, Operation: tt.op, DeadlineMS: deadline}))
			require.Contains(t, vpp.holds(), refusedDummy)

			if tt.loseAt == "" {
				vpp.lose()
			} else {
				vpp.loseAt(tt.loseAt)
			}
			if tt.early {
				connectAgain(tt.restarted)
			}
			err := send("ze-plugin-callback:config-operation-rollback", rpc.ConfigOperationRollbackInput{
				TransactionID: id, Operations: []rpc.ConfigOperation{tt.op}, DeadlineMS: deadline,
			})
			if tt.early {
				require.NoError(t, err, "Ze is connected again, so the undo is over")
			} else {
				require.Error(t, err, "the undo met no connection")
			}
			require.NoError(t, send(engineCompleteMethod, rpc.ConfigCompleteInput{TransactionID: id, DeadlineMS: deadline}))
			if !tt.early {
				connectAgain(tt.restarted)
			}
			wantEarlier("after the undo")

			vpp.lose()
			connectAgain(true)
			wantEarlier("after another restart")
			require.False(t, applyIsOwed())
		})
	}
}

// TestRefusedOperationsAreTakenBack runs the engine over commits whose add-interface operation VPP
// carries out too late, and whose undo it does not answer. The interface then stays in VPP.
//
// VALIDATES: a second commit that ends the same way is taken back with the first one, and an
// interface that a refused commit left is not one that was there before the next commit. The
// error of the operation names its interface.
// PREVENTS: an interface of a refused commit that stays in VPP, and a repeated commit that fails
// because its interface is there already.
//
// MUTATION: drop settleOwedUndo from OnConfigOperationApply in register.go, and both cases are
// red. Drop afterOwedUndo from readHeldFrom, and the second case is red.
func TestRefusedOperationsAreTakenBack(t *testing.T) {
	const secondDummy = "dum9"
	config := func(second string) string {
		dummies := `"dum0":{"unit":{"default":{"ipv4":{"address":"` + earlierAddress + `"}}}}`
		if second != "" {
			dummies += `,"` + second + `":{"unit":{"default":{"ipv4":{"address":"` + newAddress + `"}}}}`
		}
		return `{"interface":{"backend":"` + vppBackendName + `","dummy":{` + dummies + `}}}`
	}
	start := func(t *testing.T) (*fakeVPP, *engineBus, func(method string, input any) error) {
		t.Helper()
		record := adoptions.Swap(nil)
		routesForLease.drop()
		t.Cleanup(func() { // It runs after the engine stopped.
			adoptions.Store(record)
			routesForLease.drop()
		})
		newDHCPClientRecorder(t)
		vpp := startFakeVPP(t)
		bus := &engineBus{recordingEventBus: newRecordingEventBus()}
		bridge := startEngineWith(t, bus, config(""))
		return vpp, bus, func(method string, input any) error {
			t.Helper()
			data, err := json.Marshal(input)
			require.NoError(t, err)
			return engineAnswer(bridge.SendCallback(t.Context(), method, data))
		}
	}
	wantEarlier := func(t *testing.T, vpp *fakeVPP) {
		t.Helper()
		require.Eventually(t, func() bool {
			held := vpp.holds()
			return len(held) == 2 && slices.Equal(held["dum0"].addresses, []string{earlierAddress})
		}, engineWait, enginePoll, "VPP does not hold the network card and the earlier config alone")
	}
	verify := func(name string) rpc.ConfigVerifyInput {
		return rpc.ConfigVerifyInput{Sections: []rpc.ConfigSection{{Root: configRootInterface, Data: config(name)}}}
	}
	// refuse commits the interface name, and leaves it in VPP.
	refuse := func(t *testing.T, vpp *fakeVPP, send func(string, any) error, name string) {
		t.Helper()
		deadline := time.Now().Add(engineWait).UnixMilli()
		vpp.leave(false, nil)
		require.NoError(t, send(engineVerifyMethod, verify(name)))
		silent := from("create " + name)
		vpp.leave(false, func(request string) bool {
			vpp.late = request == "create "+name // The undo is not carried out at all.
			return silent(request)
		})
		err := send(engineApplyMethod, rpc.ConfigOperationApplyInput{
			TransactionID: "add " + name, Operation: ifaceInterfaceOperation(operationAddInterface, name, TypeDummy), DeadlineMS: deadline,
		})
		require.ErrorContains(t, err, "add-interface "+name)
		require.NoError(t, send(engineCompleteMethod, rpc.ConfigCompleteInput{TransactionID: "add " + name, DeadlineMS: deadline}))
		require.Contains(t, vpp.holds(), name)
		require.True(t, undoIsOwed())
	}

	t.Run("two commits, and then a reconnect", func(t *testing.T) {
		vpp, bus, send := start(t)
		wantEarlier(t, vpp)
		refuse(t, vpp, send, refusedDummy)
		refuse(t, vpp, send, secondDummy)

		vpp.leave(false, nil)
		_, err := bus.Emit(vppevents.Namespace, vppevents.EventReconnected, "")
		require.NoError(t, err)

		wantEarlier(t, vpp)
		require.Eventually(t, func() bool { return !applyIsOwed() }, engineWait, enginePoll)
	})

	t.Run("the same commit again, and another part of it fails", func(t *testing.T) {
		const id = "again"
		vpp, _, send := start(t)
		wantEarlier(t, vpp)
		refuse(t, vpp, send, refusedDummy)

		vpp.leave(false, nil)
		deadline := time.Now().Add(engineWait).UnixMilli()
		require.NoError(t, send(engineVerifyMethod, verify(refusedDummy)))
		add, configure := ifaceInterfaceOperation(operationAddInterface, refusedDummy, TypeDummy), ifaceConfigureOperation(nil)
		for _, op := range []rpc.ConfigOperation{add, configure} {
			require.NoError(t, send(engineApplyMethod, rpc.ConfigOperationApplyInput{TransactionID: id, Operation: op, DeadlineMS: deadline}))
		}
		require.Equal(t, []string{newAddress}, vpp.holds()[refusedDummy].addresses)
		require.NoError(t, send("ze-plugin-callback:config-operation-rollback", rpc.ConfigOperationRollbackInput{
			TransactionID: id, Operations: []rpc.ConfigOperation{configure, add}, DeadlineMS: deadline,
		}))
		require.NoError(t, send(engineCompleteMethod, rpc.ConfigCompleteInput{TransactionID: id, DeadlineMS: deadline}))

		wantEarlier(t, vpp)
		require.False(t, applyIsOwed())
	})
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
