// Design: docs/architecture/config/syntax.md -- an address belongs to one peer or to one dynamic group, never to both
// Overview: created_peer_in_range.go -- the refusals under test

package reactor

import (
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
)

// createdPeerTree is the settings `create bgp peer <address> asn 65002 local-address auto` sends.
func createdPeerTree() map[string]any {
	return map[string]any{
		"connection": map[string]any{"local": map[string]any{"ip": "auto"}},
		"session":    map[string]any{"asn": map[string]any{"remote": "65002"}},
	}
}

// requireRefusal answers the operator refusal err holds.
func requireRefusal(t *testing.T, err error) *opererr.Error {
	t.Helper()
	var refusal *opererr.Error
	require.True(t, errors.As(err, &refusal), "want an operator refusal, got %T: %v", err, err)
	return refusal
}

// TestCreatePeerInsideARunningGroupRangeIsRefused creates one peer inside and
// one outside the range of a running dynamic group.
//
// VALIDATES: the creation inside is refused, naming the address, the range and
// the group, and leaves no peer, mark or configuration entry; the one outside
// runs.
// PREVENTS: a command that builds what a commit refuses.
// Break: drop both createdPeerInRangeLocked calls from AddDynamicPeerWithGrant
// and the first creation succeeds.
func TestCreatePeerInsideARunningGroupRangeIsRefused(t *testing.T) {
	r := newDynamicPeerReactor(t, 65001, 0x0A000001)
	api := &reactorAPIAdapter{r: r}
	r.mu.Lock()
	r.dynamicGroups = []*DynamicGroupConfig{newTestDynamicGroup("ix", []string{"192.0.2.0/24"}, 100)}
	r.mu.Unlock()

	inside := netip.MustParseAddr("192.0.2.10")
	refusal := requireRefusal(t, api.AddDynamicPeer(inside, createdPeerTree()))
	assert.Equal(t, "192.0.2.10 is inside the range 192.0.2.0/24 of bgp group ix", refusal.Problem())
	assert.Contains(t, refusal.Why(), "The range is changed in the configuration, not at this prompt")
	assert.Equal(t, "ze config edit", refusal.Fix())
	assert.Empty(t, api.CreatedPeers())
	r.mu.RLock()
	_, exists := r.findPeerByAddr(inside)
	r.mu.RUnlock()
	assert.False(t, exists)

	require.NoError(t, api.AddDynamicPeer(netip.MustParseAddr("198.51.100.10"), createdPeerTree()))
}

// TestRangeOverACreatedPeerIsRefused applies, then verifies, a group set whose
// new range holds the address of a peer the operator created.
//
// VALIDATES: both steps refuse, naming the peer's address and the range; the
// running group set and the created peer are as before; a range beside the
// address installs; a load that read no groups judges nothing.
// PREVENTS: a reload that brings the overlap in behind a running peer, or that
// ends the peer's session without a word.
// Break: drop the refuseRangesOverCreatedPeersLocked call from
// planDynamicGroupsLocked and the first apply succeeds.
func TestRangeOverACreatedPeerIsRefused(t *testing.T) {
	r := newDynamicPeerReactor(t, 65001, 0x0A000001)
	api := &reactorAPIAdapter{r: r}
	created := netip.MustParseAddr("192.0.2.10")
	require.NoError(t, api.AddDynamicPeer(created, createdPeerTree()))

	over := []*DynamicGroupConfig{newTestDynamicGroup("ix", []string{"192.0.2.0/24"}, 100)}
	const problem = "the range 192.0.2.0/24 of bgp group ix contains 192.0.2.10, the address of a running peer that `create bgp peer` added"

	applied := requireRefusal(t, api.reconcileDynamicGroupsJournaled(over, "test", &internalJournal{}))
	assert.Equal(t, problem, applied.Problem())
	assert.Equal(t, `ze cli -c "delete bgp peer 192.0.2.10"`, applied.Fix())
	r.mu.RLock()
	installed := len(r.dynamicGroups)
	_, kept := r.findPeerByAddr(created)
	r.mu.RUnlock()
	assert.Zero(t, installed, "a refused group set must not be installed")
	assert.True(t, kept, "the created peer keeps running")

	assert.Equal(t, problem, requireRefusal(t, r.verifyRangesOverCreatedPeers(dynamicGroupsReadAs(over))).Problem())
	require.NoError(t, r.verifyRangesOverCreatedPeers(dynamicGroupsLoad{groups: over}))

	beside := newTestDynamicGroup("ix", []string{"198.51.100.0/24"}, 100)
	reloadDynamicGroups(t, r, beside)
}

// TestVerifyConfigRefusesARangeOverACreatedPeer hands the reload coordinator's
// verify step a candidate whose group covers a created peer.
//
// VALIDATES: the candidate is refused before any plugin applies it.
// PREVENTS: the refusal arriving at the apply step only, after other parts of
// the configuration changed.
// Break: drop the verifyRangesOverCreatedPeers call from VerifyConfig; the
// error is nil.
func TestVerifyConfigRefusesARangeOverACreatedPeer(t *testing.T) {
	r := newDynamicPeerReactor(t, 65001, 0x0A000001)
	api := &reactorAPIAdapter{r: r}
	require.NoError(t, api.AddDynamicPeer(netip.MustParseAddr("185.1.69.10"), createdPeerTree()))

	refusal := requireRefusal(t, api.VerifyConfig(dynamicGroupTree()))
	assert.Contains(t, refusal.Problem(), "the range 185.1.69.0/24 of bgp group ix contains 185.1.69.10")
}

// requireCreatedPeerGone checks that nothing of the created peer at addr, whose
// configuration entry was name, is left, and that the log says why.
func requireCreatedPeerGone(t *testing.T, r *Reactor, addr netip.Addr, name, logged, heldRange string) {
	t.Helper()
	r.mu.RLock()
	_, running := r.findPeerByAddr(addr)
	r.mu.RUnlock()
	assert.False(t, running, "the created peer must leave")
	api := &reactorAPIAdapter{r: r}
	assert.Empty(t, api.CreatedPeers())
	_, _, entries := copyToPeerList(api.GetConfigTree())
	assert.NotContains(t, entries, name, "the running configuration must not name the peer")
	assert.Contains(t, logged, "code="+codeCreatedPeerRemoved)
	assert.Contains(t, logged, "peer="+addr.String())
	assert.Contains(t, logged, `group="bgp group ix"`)
	assert.Contains(t, logged, "range="+heldRange)
	assert.Contains(t, logged, "stays removed")
	assert.Contains(t, logged, "create bgp peer "+addr.String()+" asn 65002")
}

// TestReturningConfigurationRemovesACreatedPeer brings back a configuration
// whose range contains the address of a peer the operator created meanwhile, by
// the calls of a revert and by those of a compensation.
//
// VALIDATES: the earlier configuration is accepted and its group installed; the
// created peer is told Cease, Peer De-configured, and leaves with its mark and
// its configuration entry; the log names the peer, the group and the range
// under a registered code; once the return ended, a range over a created peer
// is refused again.
// PREVENTS: a confirmed commit that cannot revert, which keeps the router on
// the configuration its operator lost access through.
// Break: drop the configReturns test from refuseRangesOverCreatedPeersLocked
// and both rows go red at the first step; drop yieldCreatedPeersLocked from the
// apply of reconcileDynamicGroupsJournaled and the peer stays.
func TestReturningConfigurationRemovesACreatedPeer(t *testing.T) {
	flows := []struct {
		name  string
		steps func(t *testing.T, api *reactorAPIAdapter)
	}{
		{"revert", func(t *testing.T, api *reactorAPIAdapter) {
			t.Helper()
			require.NoError(t, api.VerifyConfig(dynamicGroupTree()))
			require.NoError(t, api.ApplyConfigDiff(dynamicGroupTree()))
		}},
		{"compensation", func(t *testing.T, api *reactorAPIAdapter) {
			t.Helper()
			require.NoError(t, api.RestoreCreatedPeers(dynamicGroupTree(), nil))
			require.NoError(t, api.ApplyConfigDiff(dynamicGroupTree()))
			require.NoError(t, api.RestoreCreatedPeers(dynamicGroupTree(), nil))
		}},
	}
	for _, flow := range flows {
		t.Run(flow.name, func(t *testing.T) {
			sink := captureReactorLog(t)
			r := newDynamicPeerReactor(t, 65001, 0x0A000001)
			api := &reactorAPIAdapter{r: r}
			addr := netip.MustParseAddr("185.1.69.10")
			require.NoError(t, api.AddDynamicPeer(addr, createdPeerTree()))
			name := api.CreatedPeers()[addr]
			require.NotEmpty(t, name)

			session, client := shutdownTestSession(t, fsm.StateEstablished)
			r.mu.RLock()
			peer, running := r.findPeerByAddr(addr)
			r.mu.RUnlock()
			require.True(t, running)
			peer.mu.Lock()
			peer.session = session
			peer.mu.Unlock()
			got := readOne(client)

			end := api.BeginConfigReturn()
			flow.steps(t, api)
			end()

			requireCreatedPeerGone(t, r, addr, name, sink.String(), "185.1.69.0/24")
			assert.NotNil(t, diagnostic.Lookup(codeCreatedPeerRemoved))
			select {
			case msg, ok := <-got:
				require.True(t, ok, "socket closed with no NOTIFICATION on it")
				require.GreaterOrEqual(t, len(msg), message.HeaderLen+2)
				assert.Equal(t, []byte{byte(message.NotifyCease), message.NotifyCeasePeerDeconfigured},
					msg[message.HeaderLen:message.HeaderLen+2])
			case <-time.After(5 * time.Second):
				t.Fatal("the removed peer was never told why")
			}
			r.mu.RLock()
			groups := r.dynamicGroups
			r.mu.RUnlock()
			require.Len(t, groups, 1, "the earlier configuration must be back")
			assert.Equal(t, "ix", groups[0].GroupName)

			require.NoError(t, api.AddDynamicPeer(netip.MustParseAddr("198.51.100.10"), createdPeerTree()))
			over := newTestDynamicGroup("other", []string{"198.51.100.0/24"}, 100)
			assert.NotEmpty(t, requireRefusal(t, r.verifyRangesOverCreatedPeers(dynamicGroupsReadAs([]*DynamicGroupConfig{over}))).Problem())
		})
	}
}

// TestUndoneRangeRemovalRemovesACreatedPeer rolls back the step that freed a
// range after the operator created a peer in it.
//
// VALIDATES: the group set of before is back, and the created peer is gone with
// its mark and entry, logged under the same code.
// PREVENTS: a rejected commit that leaves the peer inside the range it
// restored, which is the overlap every other door refuses.
// Break: drop yieldCreatedPeersLocked from the undo of
// reconcileDynamicGroupsJournaled; the peer stays.
func TestUndoneRangeRemovalRemovesACreatedPeer(t *testing.T) {
	sink := captureReactorLog(t)
	r := newDynamicPeerReactor(t, 65001, 0x0A000001)
	api := &reactorAPIAdapter{r: r}
	r.mu.Lock()
	r.dynamicGroups = []*DynamicGroupConfig{newTestDynamicGroup("ix", []string{"192.0.2.0/24"}, 100)}
	r.mu.Unlock()
	journal := reloadDynamicGroups(t, r)
	addr := netip.MustParseAddr("192.0.2.10")
	require.NoError(t, api.AddDynamicPeer(addr, createdPeerTree()))
	name := api.CreatedPeers()[addr]

	assert.Empty(t, journal.Rollback())

	requireCreatedPeerGone(t, r, addr, name, sink.String(), "192.0.2.0/24")
	r.mu.RLock()
	defer r.mu.RUnlock()
	assert.Len(t, r.dynamicGroups, 1)
}

// TestUndoneReturnLeavesTheCreatedPeerRemoved undoes the return of a
// configuration that removed a created peer, then runs the step of the
// compensation that marks and rebuilds created peers.
//
// VALIDATES: the group of the undone return is gone and the peer stays removed.
// PREVENTS: a peer the log called removed coming back without a command.
// Break: pass RestoreCreatedPeers a tree that still holds the peer's entry; the
// peer runs again.
func TestUndoneReturnLeavesTheCreatedPeerRemoved(t *testing.T) {
	sink := captureReactorLog(t)
	r := newDynamicPeerReactor(t, 65001, 0x0A000001)
	api := &reactorAPIAdapter{r: r}
	addr := netip.MustParseAddr("185.1.69.10")
	require.NoError(t, api.AddDynamicPeer(addr, createdPeerTree()))
	created := api.CreatedPeers()
	before := api.ReloadRunning(dynamicGroupTree())

	end := api.BeginConfigReturn()
	defer end()
	journal := reloadDynamicGroups(t, r, newTestDynamicGroup("ix", []string{"185.1.69.0/24"}, 100))
	assert.Empty(t, journal.Rollback())
	require.NoError(t, api.RestoreCreatedPeers(before, created))

	requireCreatedPeerGone(t, r, addr, created[addr], sink.String(), "185.1.69.0/24")
	r.mu.RLock()
	defer r.mu.RUnlock()
	assert.Empty(t, r.dynamicGroups)
}

// TestCompensationSkipsACreatedPeerInsideARunningRange runs the compensation
// step while the returned group is installed, with a tree that still holds the
// entry of the peer it removed.
//
// VALIDATES: the step succeeds and builds no peer.
// PREVENTS: a compensation refused, and retried by every later reload, because
// of a peer whose address the group holds.
// Break: drop the createdPeerInRangeLocked test from createdPeersToRebuild; the
// peer runs beside the group.
func TestCompensationSkipsACreatedPeerInsideARunningRange(t *testing.T) {
	r := newDynamicPeerReactor(t, 65001, 0x0A000001)
	api := &reactorAPIAdapter{r: r}
	addr := netip.MustParseAddr("192.0.2.10")
	require.NoError(t, api.AddDynamicPeer(addr, createdPeerTree()))
	created := api.CreatedPeers()
	before := api.GetConfigTree()

	end := api.BeginConfigReturn()
	defer end()
	reloadDynamicGroups(t, r, newTestDynamicGroup("ix", []string{"192.0.2.0/24"}, 100))
	require.NoError(t, api.RestoreCreatedPeers(before, created))

	r.mu.RLock()
	defer r.mu.RUnlock()
	_, running := r.findPeerByAddr(addr)
	assert.False(t, running)
}
