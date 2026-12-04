// Design: docs/architecture/ike/ipsec-10-cli-diag.md -- Tab completion of the peer name
// Related: complete_peer.go -- the two producers under test

package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/ike/engine"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// completionValues answers the candidate values in the order a producer gave them.
func completionValues(candidates []pluginserver.Completion) []string {
	values := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		values = append(values, candidate.Value)
	}
	return values
}

// useActiveTable installs an SA table holding one SA per peer name given, each
// on its own SPI pair, and restores no table after the test.
func useActiveTable(t *testing.T, peerNames ...string) {
	t.Helper()
	table := engine.NewSATable()
	for i, name := range peerNames {
		sa := &engine.SA{PeerName: name, State: engine.StateEstablished}
		sa.InitiatorSPI[0] = byte(i + 1)
		require.True(t, table.Insert(sa), "SA %d for %s collided in the table", i, name)
	}
	engine.SetActiveTableForTest(table)
	t.Cleanup(func() { engine.SetActiveTableForTest(nil) })
}

// useActivePeers installs an active peer map holding the names given, and
// restores no map after the test.
func useActivePeers(t *testing.T, names ...string) {
	t.Helper()
	peers := make(map[string]*engine.PeerSession, len(names))
	for _, name := range names {
		peers[name] = new(engine.PeerSession)
	}
	engine.SetActivePeersForTest(peers)
	t.Cleanup(func() { engine.SetActivePeersForTest(nil) })
}

// TestCompletePeersWithSA proves `show vpn ipsec peer name <Tab>` offers the
// peers the show handler can answer for. Method: fill the SA table with two
// SAs of one peer and one of another, fill the peer map with a peer holding no
// SA, and read the producer at each position.
//
// VALIDATES: the candidates are the distinct SA peer names, sorted, straight
// after the command path and after the leaf keyword.
// PREVENTS: Tab offering only the leaf keyword, which completed the line to
// `show vpn ipsec peer name name` and answered "peer not found: name".
func TestCompletePeersWithSA(t *testing.T) {
	useActiveTable(t, "west", "east", "west")
	useActivePeers(t, "east", "north", "west")

	want := []string{"east", "west"}
	candidates := completePeersWithSA(nil, nil)
	assert.Equal(t, want, completionValues(candidates))
	for _, candidate := range candidates {
		assert.Equal(t, "IPsec peer with an IKE SA", candidate.ShortHelp)
	}
	assert.Equal(t, want, completionValues(completePeersWithSA(nil, []string{peerNameLeaf})))

	// A peer already typed, or the keyword followed by a value, leaves no slot.
	assert.Empty(t, completePeersWithSA(nil, []string{"east"}))
	assert.Empty(t, completePeersWithSA(nil, []string{peerNameLeaf, "east"}))
}

// TestCompletePeersWithSANoEngine proves no candidate is invented when the IKE
// engine holds no SA table. Method: clear the table and read the producer.
//
// VALIDATES: a stopped engine offers no peer.
// PREVENTS: a nil table dereference on Tab.
func TestCompletePeersWithSANoEngine(t *testing.T) {
	engine.SetActiveTableForTest(nil)
	assert.Empty(t, completePeersWithSA(nil, nil))
	assert.Empty(t, completePeersWithSA(nil, []string{peerNameLeaf}))
}

// TestCompleteConfiguredPeers proves `clear vpn ipsec sa peer <Tab>` offers the
// peers the clear handler can act on. Method: fill the peer map with three
// peers and the SA table with one of them, and read the producer at each
// position.
//
// VALIDATES: the candidates are the active peer map's keys, sorted, straight
// after the command path and after the leaf keyword.
// PREVENTS: Tab offering only the leaf keyword, and a peer with no SA being
// left out although TerminatePeerSA acts on it.
func TestCompleteConfiguredPeers(t *testing.T) {
	useActivePeers(t, "west", "north", "east")
	useActiveTable(t, "east")

	want := []string{"east", "north", "west"}
	candidates := completeConfiguredPeers(nil, nil)
	assert.Equal(t, want, completionValues(candidates))
	for _, candidate := range candidates {
		assert.Equal(t, "Configured IPsec peer", candidate.ShortHelp)
	}
	assert.Equal(t, want, completionValues(completeConfiguredPeers(nil, []string{peerNameLeaf})))

	// A peer already typed, or the keyword followed by a value, leaves no slot.
	assert.Empty(t, completeConfiguredPeers(nil, []string{"east"}))
	assert.Empty(t, completeConfiguredPeers(nil, []string{peerNameLeaf, "east"}))
}

// TestCompleteConfiguredPeersNoEngine proves no candidate is invented when the
// IKE engine holds no peer map. Method: clear the map and read the producer.
//
// VALIDATES: a stopped engine offers no peer.
// PREVENTS: a candidate offered that TerminatePeerSA refuses.
func TestCompleteConfiguredPeersNoEngine(t *testing.T) {
	engine.SetActivePeersForTest(nil)
	assert.Empty(t, completeConfiguredPeers(nil, nil))
	assert.Empty(t, completeConfiguredPeers(nil, []string{peerNameLeaf}))
}
