// Design: docs/guide/graceful-restart.md -- which source connections became long-lived stale
// Related: gr_state.go -- recordLongLivedLocked and longLivedStale, the record under test
// Related: gr_egress.go -- longLivedInInstance, the lookup llgr-egress makes

package gr

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// newLongLivedPlugin answers a plugin whose egress state is wired as OnConfigure
// wires it. Every bgp-rib command and cleanup event succeeds and does nothing;
// a test that watches them replaces the hooks.
func newLongLivedPlugin(t *testing.T) *grPlugin {
	t.Helper()
	gp := &grPlugin{
		peerCaps:     make(map[uint64]*grPeerCap),
		peerLLGRCaps: make(map[uint64]*llgrPeerCap),
		instances:    make(map[string]*grState),
		dispatchHook: func(string, ...string) {},
		cleanupHook:  func(string) {},
	}
	gp.wireStateCallbacks()
	previous := egressState.Load()
	setEgressState(&egressFilterState{
		mu: &gp.mu, peerLLGRCaps: gp.peerLLGRCaps, state: gp.state, instances: &gp.instances,
	})
	t.Cleanup(func() {
		gp.stopAllInstances()
		setEgressState(previous)
	})
	return gp
}

// longLivedSource names one physical connection of a source in instance inst.
func longLivedSource(t *testing.T, inst string, owner, connection uint64) grSource {
	t.Helper()
	source, err := newGRSourceInInstance(inst, testPeer, owner, connection)
	require.NoError(t, err)
	return source
}

// longLivedOpen records the OPENs of source: the GR capability with restart
// seconds and the LLGR capability, each listing every family of llst.
func longLivedOpen(gp *grPlugin, source grSource, restart uint16, forwarding bool, llst map[family.Family]uint32) {
	gr := &grPeerCap{connectionID: source.connectionID, RestartTime: restart}
	llgr := &llgrPeerCap{connectionID: source.connectionID}
	declared := make([]family.Family, 0, len(llst))
	for fam, seconds := range llst {
		gr.Families = append(gr.Families, grCapFamily{Family: fam, ForwardState: forwarding})
		llgr.Families = append(llgr.Families, llgrCapFamily{Family: fam, ForwardState: forwarding, LLST: seconds})
		declared = append(declared, fam)
	}
	gp.mu.Lock()
	state := gp.ensureStateForInstanceLocked(source.networkInstance)
	state.peerCaps[source.owner] = gr
	state.peerLLGRCaps[source.owner] = llgr
	gp.mu.Unlock()
	declareLocalLLGR(gp, source, declared...)
}

func longLivedDown(gp *grPlugin, source grSource) {
	gp.handleStructuredState(source, rpc.SessionStateDown, rpc.ReasonTCPFailure)
}

func longLivedUp(gp *grPlugin, source grSource) {
	gp.handleStructuredState(source, rpc.SessionStateUp, "")
}

func longLivedEOR(gp *grPlugin, source grSource, fam family.Family) {
	gp.handleEOREvent(source, map[string]any{"eor": map[string]any{"family": fam.String()}})
}

// TestLongLivedRecordFollowsTheSource proves which connections of a source the
// state manager records as long-lived stale, and when it writes and drops the
// record.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress D21: the record
// is written with the timer, before the cleanup event and the first command to
// bgp-rib; a second session that ends while the timer runs moves it; it is kept
// per family and dropped only with the owner.
// PREVENTS: a client that replays between the timer and the record getting a
// long-lived stale route as fresh, and a record that outlives its source.
func TestLongLivedRecordFollowsTheSource(t *testing.T) {
	const owner uint64 = 701
	v4, v6 := family.IPv4Unicast, family.IPv6Unicast

	t.Run("written before the cleanup event and the first command", func(t *testing.T) {
		gp := newLongLivedPlugin(t)
		source := longLivedSource(t, "", owner, 41)
		var cleanups, commands []bool
		entered := false
		gp.cleanupHook = func(string) {
			entered = true
			cleanups = append(cleanups, gp.state.longLivedStale(owner, 41, v4))
		}
		gp.dispatchHook = func(command string, _ ...string) {
			if command == "request bgp rib source delete-with-community" {
				entered = true
			}
			if entered {
				commands = append(commands, gp.state.longLivedStale(owner, 41, v4))
			}
		}
		longLivedOpen(gp, source, 0, true, map[family.Family]uint32{v4: 3600})
		longLivedDown(gp, source)

		require.NotEmpty(t, cleanups, "the LLGR entry sends a cleanup event")
		require.NotEmpty(t, commands, "the LLGR entry sends bgp-rib commands")
		for i, recorded := range cleanups {
			assert.True(t, recorded, "cleanup event %d ran before the record was written", i)
		}
		for i, recorded := range commands {
			assert.True(t, recorded, "command %d ran before the record was written", i)
		}
	})

	t.Run("a second session that ends while the timer runs moves it", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			gp := newLongLivedPlugin(t)
			first, second := longLivedSource(t, "", owner, 41), longLivedSource(t, "", owner, 42)
			long := map[family.Family]uint32{v4: 10}
			longLivedOpen(gp, first, 0, true, long)
			longLivedDown(gp, first)
			longLivedOpen(gp, second, 0, true, long)
			longLivedUp(gp, second)
			assert.False(t, gp.state.longLivedStale(owner, 42, v4), "the live second session's routes are fresh")

			var moved []bool
			gp.dispatchHook = func(string, ...string) {
				moved = append(moved, gp.state.longLivedStale(owner, 42, v4))
			}
			longLivedDown(gp, second)
			require.NotEmpty(t, moved)
			assert.True(t, moved[0], "the first command of the second DOWN ran before the record moved")
			assert.True(t, gp.state.longLivedStale(owner, 41, v4), "the earlier connection stays covered")
			assert.False(t, gp.state.longLivedStale(owner, 43, v4))
		})
	})

	t.Run("a second session that ends after the timer expired does not", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			gp := newLongLivedPlugin(t)
			first, second := longLivedSource(t, "", owner, 41), longLivedSource(t, "", owner, 42)
			long := map[family.Family]uint32{v4: 10}
			longLivedOpen(gp, first, 0, true, long)
			longLivedDown(gp, first)
			longLivedOpen(gp, second, 0, true, long)
			longLivedUp(gp, second)
			time.Sleep(11 * time.Second)
			synctest.Wait()
			require.False(t, gp.state.llgrFamilyActive(first, v4), "the timer ended during synchronization")
			longLivedDown(gp, second)
			assert.False(t, gp.state.longLivedStale(owner, 42, v4), "RFC 9494 Section 4.2 removes those routes at once")
			assert.True(t, gp.state.longLivedStale(owner, 41, v4))
		})
	})

	t.Run("the expiry of one family leaves the other's record", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			gp := newLongLivedPlugin(t)
			source := longLivedSource(t, "", owner, 41)
			longLivedOpen(gp, source, 0, true, map[family.Family]uint32{v4: 5, v6: 60})
			longLivedDown(gp, source)
			time.Sleep(6 * time.Second)
			synctest.Wait()
			require.False(t, gp.state.familyRetained(source, v4))
			require.True(t, gp.state.familyRetained(source, v6))
			assert.True(t, gp.state.longLivedStale(owner, 41, v4), "expiry ends the timer, not the record")
			assert.True(t, gp.state.longLivedStale(owner, 41, v6))
		})
	})

	t.Run("the removal of the owner drops it, and a new owner starts without one", func(t *testing.T) {
		gp := newLongLivedPlugin(t)
		source := longLivedSource(t, "", owner, 41)
		other := longLivedSource(t, "", owner+1, 42)
		long := map[family.Family]uint32{v4: 3600}
		for _, down := range []grSource{source, other} {
			longLivedOpen(gp, down, 0, true, long)
			longLivedDown(gp, down)
		}
		require.True(t, gp.state.longLivedStale(owner, 41, v4))
		gp.onPeerRemoved(source.grPeer)
		assert.False(t, gp.state.longLivedStale(owner, 41, v4))
		assert.True(t, gp.state.longLivedStale(owner+1, 42, v4), "another owner keeps its record")

		// The same address, configured again, is another owner.
		successor := longLivedSource(t, "", owner+2, 43)
		longLivedOpen(gp, successor, 0, true, long)
		assert.False(t, gp.state.longLivedStale(owner+2, 43, v4))
	})
}
