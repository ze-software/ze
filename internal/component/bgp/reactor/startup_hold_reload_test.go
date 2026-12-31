// Design: docs/architecture/behavior/peer-lifecycle.md -- whom the startup convergence hold waits for, and what a reload changes
// Related: update_delay.go -- updateDelayHold.adopt, settleExpected
// Related: deferral_bound.go -- deferAtStart, settleStartupHolds
// Related: deferral_bound_test.go -- the bound of each network instance

package reactor

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/retainedroutes"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/test/sim"
)

const (
	holdPeerA = "127.0.0.61"
	holdPeerB = "127.0.0.62"
	holdPeerC = "127.0.0.63"
)

// holdLab is a reactor that is not running, with the peers of one network
// instance and a hold of 120 seconds for it. No peer dials: a test brings one up
// by hand (comesUp).
type holdLab struct {
	t        *testing.T
	r        *Reactor
	clk      *sim.FakeClock
	instance string
}

func newHoldLab(t *testing.T, instance string, addrs ...string) *holdLab {
	t.Helper()
	delay := UpdateDelay{MaxDelay: 120 * time.Second}
	config := &Config{}
	if instance == "" {
		config.UpdateDelay = delay
	}
	lab := &holdLab{t: t, r: New(config), clk: updateDelayClock(), instance: instance}
	lab.r.SetClock(lab.clk)
	lab.r.ctx = context.Background()
	if instance != "" {
		lab.configureInstance()
	}
	for _, addr := range addrs {
		lab.add(addr)
	}
	return lab
}

func (lab *holdLab) configureInstance() {
	lab.t.Helper()
	require.NoError(lab.t, lab.r.ConfigureInstance(lab.instance, 1001, "", nil,
		&Config{UpdateDelay: UpdateDelay{MaxDelay: 120 * time.Second}}))
}

func (lab *holdLab) add(addr string) {
	lab.t.Helper()
	require.NoError(lab.t, lab.r.AddPeerInInstance(lab.instance, barrierTestPeer(addr)))
}

func (lab *holdLab) remove(addr string) {
	lab.t.Helper()
	require.NoError(lab.t, lab.r.RemovePeerInInstance(lab.instance, barrierTestPeer(addr).Address))
}

func (lab *holdLab) start() {
	lab.r.mu.Lock()
	configured := lab.r.peersOfEveryInstanceLocked()
	lab.r.mu.Unlock()
	lab.r.deferAtStart(configured)
}

// comesUp brings up a neighbor that has no graceful restart. It owes no
// End-of-RIB, so the hold has nothing more to wait for from it.
func (lab *holdLab) comesUp(addr string) {
	lab.t.Helper()
	peer := peerInInstance(lab.t, lab.r, lab.instance, addr)
	peer.startInitialRoutes(NewSession(peer.Settings()))
}

func (lab *holdLab) accept() { lab.r.CompleteExportReconcileTx("", true) }

func (lab *holdLab) status() plugin.UpdateDelayStatus {
	return lab.r.UpdateDelayStatusInInstance(lab.instance)
}

// inEachInstance runs one case in the default instance and in blue.
func inEachInstance(t *testing.T, run func(t *testing.T, instance string)) {
	t.Helper()
	t.Run("default", func(t *testing.T) { run(t, "") })
	t.Run("blue", func(t *testing.T) { run(t, "blue") })
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-26: a neighbor that an
// accepted reload removes during the hold is no longer awaited. When it was the
// last one, the hold ends then, as converged.
// PREVENTS: a Ze that advertises nothing for the whole bound because of a
// neighbor that it no longer has.
func TestRemovedPeerLeavesTheHold(t *testing.T) {
	inEachInstance(t, func(t *testing.T, instance string) {
		lab := newHoldLab(t, instance, holdPeerA, holdPeerB)
		lab.start()
		lab.comesUp(holdPeerA)
		lab.remove(holdPeerB)
		assert.True(t, lab.status().Holding, "the reload is not accepted yet")
		lab.accept()
		assert.Equal(t, updateDelayConverged.String(), lab.status().Reason)
	})
	t.Run("the last one", func(t *testing.T) {
		lab := newHoldLab(t, "", holdPeerB)
		lab.start()
		lab.remove(holdPeerB)
		lab.accept()
		assert.Equal(t, updateDelayConverged.String(), lab.status().Reason)
	})
	t.Run("another one is awaited", func(t *testing.T) {
		lab := newHoldLab(t, "", holdPeerA, holdPeerB)
		lab.start()
		lab.remove(holdPeerB)
		lab.accept()
		assert.True(t, lab.status().Holding)
		assert.Equal(t, 1, lab.status().ExpectedPeers)
	})
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-26: a neighbor that a
// reload removes and adds again, because its settings changed, is still awaited,
// and one that the reload adds for the first time is not.
// PREVENTS: a hold that ends between the removal and the addition, and one that
// waits for the peer object that the reload replaced.
func TestReplacedPeerIsStillAwaited(t *testing.T) {
	inEachInstance(t, func(t *testing.T, instance string) {
		lab := newHoldLab(t, instance, holdPeerA, holdPeerB)
		lab.start()
		lab.comesUp(holdPeerB)
		lab.remove(holdPeerB)
		lab.add(holdPeerB)
		lab.add(holdPeerC)
		lab.comesUp(holdPeerA)
		assert.True(t, lab.status().Holding, "the new peer object of B is not up, before the reload is accepted")
		lab.accept()
		assert.True(t, lab.status().Holding, "nor after it")
		assert.Equal(t, 2, lab.status().ExpectedPeers, "C was not there at the start")
		lab.comesUp(holdPeerB)
		assert.Equal(t, updateDelayConverged.String(), lab.status().Reason)
	})
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-26: a refused reload
// changes nothing about whom the hold waits for. The transaction tells the
// reactor of the refusal before it puts the neighbor back.
// PREVENTS: a hold that ends because of a reload that never took effect.
func TestRefusedReloadKeepsTheHold(t *testing.T) {
	inEachInstance(t, func(t *testing.T, instance string) {
		lab := newHoldLab(t, instance, holdPeerA, holdPeerB)
		lab.start()
		lab.comesUp(holdPeerA)
		lab.remove(holdPeerB)
		lab.r.CompleteExportReconcileTx("", false)
		lab.add(holdPeerB)
		require.True(t, lab.status().Holding)
		assert.Equal(t, 2, lab.status().ExpectedPeers)
		lab.comesUp(holdPeerB)
		assert.Equal(t, updateDelayConverged.String(), lab.status().Reason)
	})
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-25: a network instance
// that a reload removes and a later one adds again goes on with the rest of its
// hold. It ends at the first bound, or when the neighbors of the start are done.
// PREVENTS: an instance that advertises in the middle of its deferral because
// the operator bound it to another table, and one that waits 120 seconds more.
func TestInstanceAddedAgainKeepsTheRestOfItsHold(t *testing.T) {
	back := func(t *testing.T, addrs ...string) *holdLab {
		lab := newHoldLab(t, "blue", holdPeerA, holdPeerB)
		lab.start()
		lab.clk.Add(50 * time.Second)
		require.NoError(t, lab.r.RemoveInstance("blue"))
		lab.accept()
		lab.clk.Add(10 * time.Second)
		lab.configureInstance()
		for _, addr := range addrs {
			lab.add(addr)
		}
		lab.accept()
		return lab
	}
	t.Run("the bound of the start", func(t *testing.T) {
		lab := back(t, holdPeerA, holdPeerB)
		lab.comesUp(holdPeerA)
		lab.clk.Add(59 * time.Second)
		status := lab.status()
		assert.True(t, status.Holding, "119 seconds after the start")
		assert.Equal(t, 120, status.MaxDelaySeconds)
		assert.Equal(t, 2, status.ExpectedPeers)
		lab.clk.Add(time.Second)
		assert.Equal(t, updateDelayMaxDelay.String(), lab.status().Reason)
	})
	t.Run("the neighbors are done", func(t *testing.T) {
		lab := back(t, holdPeerA, holdPeerB)
		lab.comesUp(holdPeerA)
		assert.True(t, lab.status().Holding)
		lab.comesUp(holdPeerB)
		assert.Equal(t, updateDelayConverged.String(), lab.status().Reason)
	})
	t.Run("other neighbors", func(t *testing.T) {
		lab := back(t, holdPeerC)
		assert.False(t, lab.status().Holding, "no neighbor of the start is left")
	})
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-12, AC-25: an instance
// that this start did not know holds nothing when a reload adds it.
// PREVENTS: a hold that is armed from the configuration of a reload.
func TestNewInstanceDefersNothing(t *testing.T) {
	lab := newHoldLab(t, "blue", holdPeerA)
	lab.start()
	lab.instance = "green"
	lab.configureInstance()
	lab.add(holdPeerB)
	lab.accept()
	assert.False(t, lab.status().Holding)
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-27: after a restart, an
// instance with graceful restart waits for every neighbor or for max-delay, and
// establish-wait does not end that wait. It does on a cold start, and in an
// instance with no graceful restart. `show bgp update-delay` reports the bounds
// the hold runs with.
// PREVENTS: an End-of-RIB that Ze sends before bgp-rib selected its routes, at
// which the helpers drop the old ones.
func TestRestartingStartHasNoEstablishWait(t *testing.T) {
	for _, tc := range []struct {
		name         string
		restarting   bool
		capabilities func(...string) []plugin.InjectedCapability
		waited       int
	}{
		{name: "restarting", restarting: true, capabilities: declareGracefulRestart},
		{name: "cold", capabilities: declareGracefulRestart, waited: 10},
		{name: "no graceful restart", restarting: true, capabilities: noGracefulRestart, waited: 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lab := newHoldLab(t, "", holdPeerA, holdPeerB)
			lab.r.config.UpdateDelay = UpdateDelay{MaxDelay: 60 * time.Second, EstablishWait: 10 * time.Second}
			lab.r.pluginCapabilitySeam = tc.capabilities
			if tc.restarting {
				lab.r.SetRestartStart(restartedStart(t))
			}
			lab.start()
			lab.comesUp(holdPeerA)
			assert.Equal(t, tc.waited, lab.status().EstablishWaitSeconds)
			lab.clk.Add(10 * time.Second)
			if tc.waited != 0 {
				assert.Equal(t, updateDelayEstablishWait.String(), lab.status().Reason)
				return
			}
			assert.True(t, lab.status().Holding, "B is still awaited")
			lab.clk.Add(50 * time.Second)
			assert.Equal(t, updateDelayMaxDelay.String(), lab.status().Reason)
		})
	}
}

func noGracefulRestart(...string) []plugin.InjectedCapability { return nil }

// addShutDown adds a neighbor that its `shutdown` container keeps down.
func (lab *holdLab) addShutDown(addr string) {
	lab.t.Helper()
	settings := barrierTestPeer(addr)
	settings.AdminShutdown.Held = true
	require.NoError(lab.t, lab.r.AddPeerInInstance(lab.instance, settings))
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-27: a neighbor that the
// configuration keeps down is not awaited. When there is no other neighbor and no
// dynamic group, nothing is armed, and bgp-rib is told so.
// PREVENTS: a restart that is silent for 120 seconds because of a neighbor that
// `shutdown` keeps down.
func TestNeighborKeptDownIsNotAwaited(t *testing.T) {
	inEachInstance(t, func(t *testing.T, instance string) {
		lab := newHoldLab(t, instance, holdPeerA)
		lab.addShutDown(holdPeerB)
		lab.start()
		assert.Equal(t, 1, lab.status().ExpectedPeers)
		lab.comesUp(holdPeerA)
		assert.Equal(t, updateDelayConverged.String(), lab.status().Reason)
	})
	for _, tc := range []struct {
		name  string
		group func() *DynamicGroupConfig
		holds bool
	}{
		{name: "no other neighbor"},
		{name: "a dynamic group", holds: true, group: func() *DynamicGroupConfig {
			return newTestDynamicGroup("edge", []string{"127.0.1.0/24"}, 3)
		}},
		{name: "a dynamic group that is shut down", group: func() *DynamicGroupConfig {
			group := newTestDynamicGroup("edge", []string{"127.0.1.0/24"}, 3)
			group.Settings.AdminShutdown.Held = true
			return group
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lab := newHoldLab(t, "")
			lab.addShutDown(holdPeerB)
			if tc.group != nil {
				lab.r.SetDynamicGroups([]*DynamicGroupConfig{tc.group()})
			}
			bus := &deferralBus{check: func() bool { return true }}
			lab.r.SetEventBus(bus)
			lab.start()
			assert.Equal(t, tc.holds, lab.status().Holding)
			told := bgpevents.InstanceDeferralBound{}
			if tc.holds {
				told.Seconds = 120
			}
			require.Len(t, bus.events, 1)
			assert.Equal(t, []bgpevents.InstanceDeferralBound{told}, bus.events[0].Instances)
		})
	}
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-27: a neighbor that a
// reload shuts down during the hold leaves it like a removed one, through the
// reconcile of a real reload, and is awaited again when a later reload removes
// the `shutdown` container.
// PREVENTS: a hold that runs to its bound because the operator shut down the
// neighbor that did not answer.
func TestNeighborShutDownByAReloadLeavesTheHold(t *testing.T) {
	reload := func(t *testing.T, lab *holdLab, shutDown bool) {
		t.Helper()
		second := barrierTestPeer(holdPeerB)
		second.AdminShutdown.Held = shutDown
		require.NoError(t, (&reactorAPIAdapter{r: lab.r}).reconcilePeers(
			[]*PeerSettings{barrierTestPeer(holdPeerA), second}, lab.r.globals(), dynamicGroupsNotRead, "test reload"))
	}
	t.Run("it was the last one", func(t *testing.T) {
		lab := newHoldLab(t, "", holdPeerA, holdPeerB)
		lab.start()
		lab.comesUp(holdPeerA)
		reload(t, lab, true)
		assert.Equal(t, updateDelayConverged.String(), lab.status().Reason)
	})
	t.Run("released again", func(t *testing.T) {
		lab := newHoldLab(t, "", holdPeerA, holdPeerB)
		lab.start()
		reload(t, lab, true)
		assert.Equal(t, 1, lab.status().ExpectedPeers)
		reload(t, lab, false)
		assert.Equal(t, 2, lab.status().ExpectedPeers)
		lab.comesUp(holdPeerA)
		assert.True(t, lab.status().Holding, "B is awaited again")
	})
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-12: while a hold runs,
// `show bgp update-delay` says what armed it, whatever a reload writes.
// PREVENTS: an answer that names the default bound and a configured one at the
// same time, and one that holds although neither is set.
func TestUpdateDelayStatusKeepsWhatArmedTheHold(t *testing.T) {
	t.Run("the default bound", func(t *testing.T) {
		lab := newHoldLab(t, "", holdPeerA)
		lab.r.config.UpdateDelay = UpdateDelay{}
		lab.r.SetRestartStart(restartedStart(t))
		lab.r.pluginCapabilitySeam = declareGracefulRestart
		lab.start()
		lab.r.config.UpdateDelay = UpdateDelay{MaxDelay: 60 * time.Second}
		status := lab.status()
		require.True(t, status.Holding)
		assert.True(t, status.MaxDelayByDefault)
		assert.False(t, status.Configured)
		assert.Equal(t, 120, status.MaxDelaySeconds)
	})
	t.Run("a written bound", func(t *testing.T) {
		lab := newHoldLab(t, "", holdPeerA)
		lab.start()
		lab.r.config.UpdateDelay = UpdateDelay{}
		status := lab.status()
		require.True(t, status.Holding)
		assert.True(t, status.Configured)
		assert.False(t, status.MaxDelayByDefault)
	})
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-4 (b): when no network
// instance defers, the reactor ends the wait that the start hook noted for
// fib-kernel, and it leaves that wait alone when one defers.
// PREVENTS: stale routes that stay until the timer of the hook, 150 seconds,
// after a start that waits for nobody.
func TestReactorEndsTheWaitOfTheStartHook(t *testing.T) {
	for _, tc := range []struct {
		name         string
		capabilities func(...string) []plugin.InjectedCapability
		want         time.Duration
	}{
		{"nothing defers", noGracefulRestart, 0},
		{"the default bound", declareGracefulRestart, retainedroutes.DefaultMaxDelay + ribevents.SelectionReleaseMargin},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := storage.CreateMemory()
			t.Cleanup(func() { require.NoError(t, store.Close()) })
			owner, err := storage.RestartMarkerFor(store)
			require.NoError(t, err)
			require.NoError(t, owner.ReserveRestartMarker())
			t.Cleanup(retainedroutes.BeforeStart(registry.BeforeStartInput{
				Config: map[string]any{"bgp": map[string]any{}}, Store: store,
			}))
			hook := retainedroutes.TakeStart()
			require.NotNil(t, hook)
			require.NotZero(t, ribevents.ActiveSelectionDeferral())

			lab := newHoldLab(t, "", holdPeerA)
			lab.r.config.UpdateDelay = UpdateDelay{}
			lab.r.pluginCapabilitySeam = tc.capabilities
			lab.r.SetRestartStart(hook)
			lab.start()
			assert.Equal(t, tc.want, ribevents.ActiveSelectionDeferral())
		})
	}
}

// Goal: the wait of the retained routes follows the longest bound of all network
// instances, wherever that one is in their order.
// Method: the default instance comes first and green last, both with max-delay 0, and
// blue between them defers for 60 seconds. The timer of the start hook runs on the real
// clock, so the test runs it in a synctest bubble. The configuration of the hook writes
// no max-delay: its own timer would end the wait after 150 seconds, and that of the
// reactor ends it after 90.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-4 (a): the wait ends the longest
// bound of all instances plus 30 seconds after the reactor armed its holds.
// PREVENTS: retained routes of blue that go at once, because the first or the last
// instance defers nothing, and ones that stay until the timer of the hook.
func TestReactorPassesOnTheLongestBoundOfAllInstances(t *testing.T) {
	const longest = 60 * time.Second
	off := UpdateDelay{Off: true}
	lab := newHoldLab(t, "", holdPeerA)
	lab.r.config.UpdateDelay = off
	lab.r.pluginCapabilitySeam = declareGracefulRestart
	require.NoError(t, lab.r.ConfigureInstance("blue", 1001, "", nil, &Config{UpdateDelay: UpdateDelay{MaxDelay: longest}}))
	require.NoError(t, lab.r.ConfigureInstance("green", 1002, "", nil, &Config{UpdateDelay: off}))
	require.NoError(t, lab.r.AddPeerInInstance("blue", barrierTestPeer(holdPeerB)))
	require.Equal(t, []string{"", "blue", "green"}, lab.r.activeInstances(), "the one that defers is neither first nor last")

	synctest.Test(t, func(t *testing.T) {
		store := storage.CreateMemory()
		t.Cleanup(func() { require.NoError(t, store.Close()) })
		owner, err := storage.RestartMarkerFor(store)
		require.NoError(t, err)
		require.NoError(t, owner.ReserveRestartMarker())
		t.Cleanup(retainedroutes.BeforeStart(registry.BeforeStartInput{
			Config: map[string]any{
				"bgp": map[string]any{},
				"network": map[string]any{"instance": map[string]any{
					"blue":  map[string]any{"table": "1001"},
					"green": map[string]any{"table": "1002"},
				}},
			},
			Store: store,
		}))
		hook := retainedroutes.TakeStart()
		require.NotNil(t, hook)
		lab.r.SetRestartStart(hook)
		lab.start()
		require.True(t, hook.Selecting(), "blue defers")

		time.Sleep(longest + ribevents.SelectionReleaseMargin - time.Nanosecond)
		synctest.Wait()
		assert.True(t, hook.Selecting(), "one nanosecond before the longest bound and its margin")
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		assert.False(t, hook.Selecting())
		assert.Zero(t, ribevents.ActiveSelectionDeferralInInstance("blue"))
	})
}
