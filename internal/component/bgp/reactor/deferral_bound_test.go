// Design: docs/architecture/behavior/peer-lifecycle.md -- the startup convergence hold, one for each network instance
// Related: deferral_bound.go -- deferAtStart, updateDelayOf
// Related: update_delay_test.go -- the hold of one instance, and its peers
// Related: restart_state_bit_test.go -- restartedStart, declareGracefulRestart
// RFC naming: untagged -- the RFC 4724 tags and their discrimination records are owed by the proof phase of the graceful restart spec

package reactor

import (
	"context"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/test/sim"
)

// deferralBus records each deferral-bound event, and what check answers while the
// event is sent.
type deferralBus struct {
	check func() bool

	mu     sync.Mutex
	events []bgpevents.DeferralBound
	early  []bool
}

func (b *deferralBus) Emit(namespace, event string, payload any) (int, error) {
	if namespace != bgpevents.Namespace || event != bgpevents.EventDeferralBound {
		return 0, nil
	}
	bound, ok := payload.(bgpevents.DeferralBound)
	if !ok {
		return 0, nil
	}
	early := b.check()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.events = append(b.events, bound)
	b.early = append(b.early, early)
	return 1, nil
}

func (b *deferralBus) Subscribe(string, string, func(any)) func() { return func() {} }

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-11, AC-12, AC-24 (c): one
// deferral-bound event for a start of BGP, before the first peer starts, with a
// row for every network instance. One with no bgp block, and one with no
// graceful restart, has the bound zero. A second StartPeers sends nothing.
// PREVENTS: a bgp-rib that selects the first routes before it knows that it has
// to wait, or that waits again in the middle of a run.
func TestReactorPublishesDeferralBoundBeforePeersStart(t *testing.T) {
	for _, tc := range []struct {
		name       string
		restarting bool
		written    UpdateDelay
		blue       bgpevents.InstanceDeferralBound
	}{
		{"restarting", true, UpdateDelay{}, bgpevents.InstanceDeferralBound{NetworkInstance: "blue", Seconds: 120, Default: true}},
		{"cold", false, UpdateDelay{}, bgpevents.InstanceDeferralBound{NetworkInstance: "blue"}},
		{"written", true, UpdateDelay{MaxDelay: 45 * time.Second}, bgpevents.InstanceDeferralBound{NetworkInstance: "blue", Seconds: 45}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := New(&Config{ListenAddr: "127.0.0.1:0", ConfigTree: map[string]any{
				"network": map[string]any{"instance": map[string]any{
					"blue":  map[string]any{"table": "1001"},
					"green": map[string]any{"table": "1002"},
				}},
			}})
			if tc.restarting {
				r.SetRestartStart(restartedStart(t))
			}
			r.pluginCapabilitySeam = func(selectors ...string) []plugin.InjectedCapability {
				if slices.Contains(selectors, "blue-edge") {
					return declareGracefulRestart()
				}
				return nil
			}
			bus := &deferralBus{check: func() bool {
				r.mu.RLock()
				defer r.mu.RUnlock()
				started := r.peersStarted
				r.forEachPeerLocked(func(_ peerKey, peer *Peer) { started = started || peerStarted(peer) })
				return !started
			}}
			r.SetEventBus(bus)
			srv := newBorrowedPluginServer(t, r)
			r.SetPluginServer(srv)
			require.NoError(t, r.ConfigureInstance("blue", 1001, "", nil, &Config{LocalAS: 65000, RouterID: 0x01020304, UpdateDelay: tc.written}))
			require.NoError(t, r.AddPeer(barrierTestPeer("127.0.0.91")))
			edge := barrierTestPeer("127.0.0.92")
			edge.Name = "blue-edge"
			require.NoError(t, r.AddPeerInInstance("blue", edge))
			require.NoError(t, r.StartWithContext(t.Context()))
			t.Cleanup(func() { stopAndWait(t, r) })
			require.NoError(t, srv.WaitForStartupComplete(t.Context()))

			require.NoError(t, r.StartPeers())
			require.NoError(t, r.StartPeers())

			bus.mu.Lock()
			defer bus.mu.Unlock()
			require.Len(t, bus.events, 1, "one event for a start of BGP")
			assert.Equal(t, []bool{true}, bus.early, "the event comes before the first peer starts")
			assert.Equal(t, []bgpevents.InstanceDeferralBound{{}, tc.blue, {NetworkInstance: "green"}}, bus.events[0].Instances)
		})
	}
}

// deferralLab is a reactor with the default instance and blue. Each has one peer
// that is up and owes no End-of-RIB, and one that never comes up.
type deferralLab struct {
	r           *Reactor
	clk         *sim.FakeClock
	main, blue  *Peer
	configured  map[peerKey]*Peer
	neverInBlue peerKey
}

func newDeferralLab(t *testing.T, mainDelay, blueDelay UpdateDelay) *deferralLab {
	t.Helper()
	r := New(&Config{UpdateDelay: mainDelay})
	require.NoError(t, r.ConfigureInstance("blue", 1001, "", nil, &Config{UpdateDelay: blueDelay}))
	lab := &deferralLab{r: r, clk: updateDelayClock(), configured: make(map[peerKey]*Peer)}
	r.SetClock(lab.clk)
	r.ctx = context.Background()
	add := func(instance, addr string) *Peer {
		peer := updateDelayTestPeer(r)
		peer.settings.NetworkInstance = instance
		key := peerKey{instance: instance, addr: netip.AddrPortFrom(netip.MustParseAddr(addr), 179)}
		lab.configured[key] = peer
		return peer
	}
	lab.main = add("", "192.0.2.1")
	add("", "192.0.2.2")
	lab.blue = add("blue", "192.0.2.1")
	add("blue", "192.0.2.2")
	lab.neverInBlue = peerKey{instance: "blue", addr: netip.MustParseAddrPort("192.0.2.2:179")}
	return lab
}

func (lab *deferralLab) establish() {
	lab.main.startInitialRoutes(lab.main.testInitialSync())
	lab.blue.startInitialRoutes(lab.blue.testInitialSync())
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-19: each peer waits for
// the hold of its own network instance, the end of one hold leaves the other one,
// and `show bgp update-delay` reports each.
// PREVENTS: a max-delay written in a VRF that holds nothing there, or that holds
// back the peers of the default instance.
func TestInstanceHoldUsesItsOwnMaxDelay(t *testing.T) {
	t.Run("blue only", func(t *testing.T) {
		lab := newDeferralLab(t, UpdateDelay{}, UpdateDelay{MaxDelay: 30 * time.Second})
		lab.r.deferAtStart(lab.configured)
		lab.establish()
		requireInitialUpdateRan(t, lab.main, "the default instance has no hold")
		requireInitialUpdateHeld(t, lab.blue, "blue holds for its own max-delay")
		assert.False(t, lab.r.UpdateDelayStatus().Holding)
		status := lab.r.UpdateDelayStatusInInstance("blue")
		assert.True(t, status.Holding)
		assert.True(t, status.Configured)
		assert.Equal(t, 30, status.MaxDelaySeconds)
		assert.Equal(t, 2, status.ExpectedPeers, "the peers of blue alone")

		lab.clk.Add(30 * time.Second)
		requireInitialUpdateRan(t, lab.blue, "blue releases at its max-delay")
		assert.Equal(t, updateDelayMaxDelay.String(), lab.r.UpdateDelayStatusInInstance("blue").Reason)
	})
	t.Run("default only", func(t *testing.T) {
		lab := newDeferralLab(t, UpdateDelay{MaxDelay: 60 * time.Second}, UpdateDelay{})
		lab.r.deferAtStart(lab.configured)
		lab.establish()
		requireInitialUpdateRan(t, lab.blue, "blue has no hold")
		requireInitialUpdateHeld(t, lab.main, "the default instance holds for its own max-delay")
		assert.False(t, lab.r.UpdateDelayStatusInInstance("blue").Holding)
	})
	t.Run("one converges", func(t *testing.T) {
		lab := newDeferralLab(t, UpdateDelay{MaxDelay: 60 * time.Second}, UpdateDelay{MaxDelay: 60 * time.Second})
		delete(lab.configured, lab.neverInBlue)
		lab.r.deferAtStart(lab.configured)
		lab.establish()
		requireInitialUpdateRan(t, lab.blue, "every peer of blue is done")
		requireInitialUpdateHeld(t, lab.main, "a peer of blue says nothing about the default instance")
	})
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-11, AC-12: with no
// max-delay written, a restarting start with graceful restart holds for 120
// seconds and says that this is the default. A cold start, a start with no
// graceful restart left and a written zero hold nothing, and a reload that adds
// max-delay afterwards arms nothing.
// PREVENTS: a Ze that restarted advertising before it learned its routes again,
// which makes its helpers drop the ones it kept.
func TestUpdateDelayHoldArmsOnDefaultBound(t *testing.T) {
	for _, tc := range []struct {
		name            string
		written         UpdateDelay
		cold, noRestart bool
		holds           bool
	}{
		{name: "restarting", holds: true},
		{name: "cold", cold: true},
		{name: "no graceful restart", noRestart: true},
		{name: "max-delay 0", written: UpdateDelay{Off: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lab := newDeferralLab(t, tc.written, UpdateDelay{Off: true})
			if !tc.cold {
				lab.r.SetRestartStart(restartedStart(t))
			}
			lab.r.pluginCapabilitySeam = declareGracefulRestart
			if tc.noRestart {
				lab.r.pluginCapabilitySeam = func(...string) []plugin.InjectedCapability { return nil }
			}
			lab.r.deferAtStart(lab.configured)
			lab.establish()

			status := lab.r.UpdateDelayStatus()
			assert.Equal(t, tc.holds, status.Holding)
			assert.Equal(t, tc.holds, status.MaxDelayByDefault)
			assert.False(t, status.Configured, "the operator wrote no bound")
			if !tc.holds {
				requireInitialUpdateRan(t, lab.main, "nothing holds the first advertisement")
				lab.r.config.UpdateDelay = UpdateDelay{MaxDelay: time.Hour}
				lab.r.deferAtStart(lab.configured)
				assert.False(t, lab.r.UpdateDelayStatus().Holding, "a reload arms nothing")
				return
			}
			assert.Equal(t, 120, status.MaxDelaySeconds)
			lab.clk.Add(119 * time.Second)
			requireInitialUpdateHeld(t, lab.main, "the default bound has not passed")
			lab.clk.Add(time.Second)
			requireInitialUpdateRan(t, lab.main, "the default bound ends the hold")
		})
	}
}
