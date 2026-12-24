// Design: docs/architecture/gtsm.md -- when the reactor publishes the GTSM kernel state
// Overview: gtsm.go -- publishGTSMKernelState, the code under test
// Related: gtsm_test.go -- the publications of dynamic members and of a reconcile

package reactor

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/gtsm"
	"github.com/ze-software/ze/internal/core/bgp/configop"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// recordGTSMSets redirects the gtsm component's reconcile entry point and keeps
// every publication, so a test can count them and read the last one.
func recordGTSMSets(t *testing.T) *[]gtsmSet {
	t.Helper()
	published := &[]gtsmSet{}
	previous := setGTSMPeers
	setGTSMPeers = func(peers []gtsm.Peer, ranges []gtsm.Range) error {
		*published = append(*published, gtsmSet{peers: peers, ranges: ranges})
		return nil
	}
	t.Cleanup(func() { setGTSMPeers = previous })
	return published
}

// requireLastGTSMSet compares the last publication with the peers and the
// ranges wanted, in any order: the reactor reads both from a map.
func requireLastGTSMSet(t *testing.T, published *[]gtsmSet, want gtsmSet, msg string) {
	t.Helper()
	require.NotEmpty(t, *published, msg)
	last := (*published)[len(*published)-1]
	require.ElementsMatch(t, want.peers, last.peers, msg)
	require.ElementsMatch(t, want.ranges, last.ranges, msg)
}

// gtsmEdgeSettings is the running peer "edge" at addr, with GTSM or without.
func gtsmEdgeSettings(addr string, protected bool) *PeerSettings {
	settings := NewPeerSettings(mustParseAddr(addr), 65000, 65001, 0x01010101)
	settings.Name = "edge"
	settings.LocalAddress = mustParseAddr("192.0.2.1")
	if protected {
		settings.OutTTL = 255
		settings.MinTTL = 255
	}
	return settings
}

// gtsmPeerOperation is one operation on the peer name, as the decomposer builds
// it: `connection ttl max 1` when protected, no ttl block otherwise.
func gtsmPeerOperation(kind rpc.ConfigOperationType, name, addr string, protected bool) rpc.ConfigOperation {
	ttl := ""
	if protected {
		ttl = `,"ttl":{"max":"1"}`
	}
	op := rpc.ConfigOperation{
		ID:     "bgp-" + string(kind) + "-" + name,
		Root:   "bgp",
		Owner:  "bgp",
		Type:   kind,
		Target: rpc.ResourceRef{Kind: rpc.ResourcePeer, Peer: name},
		Params: rpc.ConfigOperationParams{Peer: name},
	}
	if kind == configop.RemovePeer {
		return op
	}
	op.Params.Config = json.RawMessage(fmt.Sprintf(
		`{"connection":{"remote":{"ip":%q},"local":{"ip":"192.0.2.1"}%s},"session":{"asn":{"local":"65000","remote":"65001"}}}`, addr, ttl))
	return op
}

// TestGTSMFollowsPeerOperations runs one peer operation as a config transaction
// runs it: apply, the operation commit, then a rejection of the whole reload,
// which rolls the operation back before its receipt.
//
// VALIDATES: the commit publishes the set the operation left, and the receipt
// publishes the set that ran before it.
// PREVENTS: a neighbor that a commit added, replaced or gave GTSM running
// without its hop-limit route and drop rules until the next reload, a removed
// one leaving them behind, and a rejected commit leaving the kernel with the
// candidate's set.
func TestGTSMFollowsPeerOperations(t *testing.T) {
	const one, two = "203.0.113.1", "203.0.113.2"
	set := func(addr string, protected bool) gtsmSet {
		if protected {
			return gtsmSet{peers: []gtsm.Peer{gtsmMember(addr)}}
		}
		return gtsmSet{ranges: []gtsm.Range{{Prefix: netip.PrefixFrom(netip.MustParseAddr(addr), 32), Port: 179}}}
	}
	tests := []struct {
		name    string
		running *PeerSettings
		op      rpc.ConfigOperation
		before  gtsmSet
		after   gtsmSet
	}{
		{"add", nil, gtsmPeerOperation(configop.AddPeer, "edge", one, true), gtsmSet{}, set(one, true)},
		{"replace", gtsmEdgeSettings(one, true), gtsmPeerOperation(configop.ModifyPeer, "edge", two, true), set(one, true), set(two, true)},
		{"ttl alone, on", gtsmEdgeSettings(one, false), gtsmPeerOperation(configop.ModifyPeer, "edge", one, true), set(one, false), set(one, true)},
		{"ttl alone, off", gtsmEdgeSettings(one, true), gtsmPeerOperation(configop.ModifyPeer, "edge", one, false), set(one, true), set(one, false)},
		{"remove", gtsmEdgeSettings(one, true), gtsmPeerOperation(configop.RemovePeer, "edge", one, true), set(one, true), gtsmSet{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			published := recordGTSMSets(t)
			r := New(&Config{Port: 179})
			if tt.running != nil {
				require.NoError(t, r.AddPeer(tt.running))
			}
			r.publishGTSMKernelState()
			requireLastGTSMSet(t, published, tt.before, "precondition: the start publishes the running set")

			j := &rfc8212TxJournal{Journal: sdk.NewJournal(), txID: "tx-gtsm"}
			_, err := r.ApplyConfigOperation(&tt.op, j)
			require.NoError(t, err)
			require.NoError(t, r.CommitConfigOperations(j.txID))
			requireLastGTSMSet(t, published, tt.after, "the commit left the kernel without the set it applied")

			require.Empty(t, j.Rollback())
			require.NoError(t, r.CompleteSourcePolicyTx(t.Context(), j.txID, false))
			requireLastGTSMSet(t, published, tt.before, "the rejection left the kernel with the candidate's set")
		})
	}
}

// TestGTSMPublishesOncePerTransaction adds three GTSM peers in one transaction
// that is accepted.
//
// VALIDATES: no operation publishes, the commit publishes all three together,
// and the accepted receipt publishes nothing more.
// PREVENTS: a commit of many peers reconciling the firewall once per peer.
func TestGTSMPublishesOncePerTransaction(t *testing.T) {
	published := recordGTSMSets(t)
	r := New(&Config{Port: 179})
	const txID = "tx-gtsm-many"

	var want []gtsm.Peer
	for i := range 3 {
		addr := fmt.Sprintf("203.0.113.%d", i+1)
		want = append(want, gtsmMember(addr))
		op := gtsmPeerOperation(configop.AddPeer, fmt.Sprintf("edge%d", i+1), addr, true)
		_, err := r.ApplyConfigOperation(&op, &rfc8212TxJournal{Journal: sdk.NewJournal(), txID: txID})
		require.NoError(t, err)
	}
	require.Empty(t, *published, "an operation reconciled the kernel on its own")

	require.NoError(t, r.CommitConfigOperations(txID))
	require.Len(t, *published, 1)
	require.ElementsMatch(t, want, (*published)[0].peers)

	require.NoError(t, r.CompleteSourcePolicyTx(t.Context(), txID, true))
	require.Len(t, *published, 1, "the accepted receipt reconciled the kernel again")
}

// TestGTSMRefusedCommitPublishesNothing spends the admission budget of an
// import change, so that the operation commit refuses.
//
// VALIDATES: a refused commit does not reach the gtsm component.
// PREVENTS: the kernel getting the set of a commit that is about to roll back.
func TestGTSMRefusedCommitPublishesNothing(t *testing.T) {
	fx := newRFC8212ImportFixture(t, false)
	published := recordGTSMSets(t)
	j := &rfc8212TxJournal{Journal: sdk.NewJournal(), txID: "tx-gtsm-refused", deadline: fx.f.clock.Now().Add(30 * time.Second)}
	require.NoError(t, fx.swap(j))
	fx.f.clock.Add(29500 * time.Millisecond)

	require.ErrorContains(t, fx.r.CommitConfigOperations(j.txID), "budget exhausted before commit")
	assert.Empty(t, *published)

	require.Empty(t, j.Rollback())
	require.NoError(t, fx.r.CompleteSourcePolicyTx(t.Context(), j.txID, false))
}

// TestGTSMReconcileRollbackWithoutGroups rolls back a reconcile whose load read
// no dynamic groups, so no dynamic step ran.
//
// VALIDATES: the rollback publishes the peers that ran before, once.
// PREVENTS: a refused reload leaving the kernel with the candidate's peers.
func TestGTSMReconcileRollbackWithoutGroups(t *testing.T) {
	const addr = "203.0.113.1"
	protected := gtsmSet{peers: []gtsm.Peer{gtsmMember(addr)}}
	plain := gtsmSet{ranges: []gtsm.Range{{Prefix: netip.MustParsePrefix(addr + "/32"), Port: 179}}}
	tests := []struct {
		name    string
		running *PeerSettings
		next    []*PeerSettings
		before  gtsmSet
		after   gtsmSet
	}{
		{"add", nil, []*PeerSettings{gtsmEdgeSettings(addr, true)}, gtsmSet{}, protected},
		{"replace", gtsmEdgeSettings(addr, true), []*PeerSettings{gtsmEdgeSettings(addr, false)}, protected, plain},
		{"remove", gtsmEdgeSettings(addr, true), nil, protected, gtsmSet{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			published := recordGTSMSets(t)
			r := New(&Config{Port: 179})
			if tt.running != nil {
				require.NoError(t, r.AddPeer(tt.running))
			}
			r.publishGTSMKernelState()
			requireLastGTSMSet(t, published, tt.before, "precondition: the start publishes the running set")

			j := &testJournal{}
			adapter := &reactorAPIAdapter{r: r}
			require.NoError(t, adapter.reconcilePeersJournaled(tt.next, Globals{}, dynamicGroupsNotRead, "test", j))
			requireLastGTSMSet(t, published, tt.after, "precondition: the reconcile publishes the candidate")

			count := len(*published)
			require.Empty(t, j.Rollback())
			requireLastGTSMSet(t, published, tt.before, "the rollback left the kernel with the candidate's set")
			assert.Len(t, *published, count+1, "the rollback published more than once")
		})
	}
}

// TestGTSMReconcileRollbackAfterAMemberWasReplaced declares the address of a
// running member as a peer of its own, through a load that read no groups, then
// rolls back.
//
// VALIDATES: the configured peer leaves the published set with the rollback.
// PREVENTS: the replaced member's address keeping a route and drop rules that
// no peer owns, until the next reload.
func TestGTSMReconcileRollbackAfterAMemberWasReplaced(t *testing.T) {
	published := recordGTSMSets(t)
	r := newGTSMGroupReactor(t, 255, 255)
	require.NotNil(t, r.tryCreateDynamicPeer(netip.MustParseAddr("10.1.0.1")))

	configured := gtsmEdgeSettings("10.1.0.1", true)
	configured.MinTTL = 254
	j := &testJournal{}
	adapter := &reactorAPIAdapter{r: r}
	require.NoError(t, adapter.reconcilePeersJournaled([]*PeerSettings{configured}, Globals{}, dynamicGroupsNotRead, "test", j))
	last := (*published)[len(*published)-1]
	require.Len(t, last.peers, 1)
	require.Equal(t, uint8(254), last.peers[0].Floor, "precondition: the configured peer replaced the member")

	require.Empty(t, j.Rollback())
	require.Empty(t, (*published)[len(*published)-1].peers, "the rolled back peer keeps its kernel state")
}

// TestGTSMFollowsCreatedPeers creates a GTSM peer by command, removes it, then
// has the undo of a rejected reload create it again.
//
// VALIDATES: each of the three publishes the set it left.
// PREVENTS: a created peer, or one a rejected reload brought back, running
// without its hop-limit route and drop rules.
func TestGTSMFollowsCreatedPeers(t *testing.T) {
	published := captureGTSMPeers(t)
	r, api, _ := newTakeoverReactor(t)
	addr := netip.MustParseAddr("192.0.2.7")
	want := []gtsm.Peer{gtsmMember("192.0.2.7")}

	require.NoError(t, api.AddDynamicPeer(addr, map[string]any{
		"connection": map[string]any{
			"local": map[string]any{"ip": "auto"},
			"ttl":   map[string]any{"max": "1"},
		},
		"session": map[string]any{"asn": map[string]any{"remote": "65002"}},
	}))
	require.Equal(t, want, *published, "the created peer has no kernel state")

	created := api.CreatedPeers()
	before, isTree := cloneTestTree(api.GetConfigTree()).(map[string]any)
	require.True(t, isTree)
	require.NoError(t, r.RemovePeer(addr))
	require.Empty(t, *published, "the removed peer keeps its kernel state")

	require.NoError(t, api.RestoreCreatedPeers(before, created))
	require.Equal(t, want, *published, "the restored peer has no kernel state")
}

// TestGTSMRangeClaimFollowsAPlainPeer adds a static peer without GTSM inside a
// GTSM dynamic range by a commit, then removes it by command.
//
// VALIDATES: its zero-floor range is published with it and leaves with it.
// PREVENTS: the wider range's rule dropping the SYN of a neighbor that asked
// for no GTSM, and a claim that outlives the neighbor and admits below-floor
// packets from its address.
func TestGTSMRangeClaimFollowsAPlainPeer(t *testing.T) {
	published := recordGTSMSets(t)
	r := newGTSMGroupReactor(t, 255, 255)
	claim := gtsm.Range{Prefix: netip.MustParsePrefix("10.1.9.9/32"), Port: 179}

	op := gtsmPeerOperation(configop.AddPeer, "edge", "10.1.9.9", false)
	j := &rfc8212TxJournal{Journal: sdk.NewJournal(), txID: "tx-gtsm-claim"}
	_, err := r.ApplyConfigOperation(&op, j)
	require.NoError(t, err)
	require.NoError(t, r.CommitConfigOperations(j.txID))
	require.NotEmpty(t, *published)
	require.Contains(t, (*published)[len(*published)-1].ranges, claim)

	require.NoError(t, r.RemovePeer(netip.MustParseAddr("10.1.9.9")))
	require.NotContains(t, (*published)[len(*published)-1].ranges, claim)
}
