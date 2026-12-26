// Design: docs/architecture/ike/ipsec-10-cli-diag.md -- Tab completion of the peer name
// Related: complete_peer.go -- the two producers under test

package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/ike/engine"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// completionValues answers the candidate values in the order a producer gave them.
func completionValues(candidates []plugindispatch.Completion) []string {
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

// TestCompletePeersWithSA proves `show vpn ipsec` publishes `limit` with
// registered key `peer` (completing `peer` after `| limit `) and answers only
// peers holding an IKE SA when narrowed.
//
// VALIDATES: `show vpn ipsec` registers `limit` with key `peer` and answers
// active-SA peers while rejecting a configured peer with no SA.
// PREVENTS: `show vpn ipsec` losing its pipe-key declaration or inventing
// entries for peers that hold no IKE SA.
func TestCompletePeersWithSA(t *testing.T) {
	useActiveTable(t, "west", "east", "west")
	useActivePeers(t, "east", "north", "west")

	filters := command.PipeFiltersForCommand(cmdShowVPNIPsec)
	require.Len(t, filters, 3)
	var limitFilter *command.PipeFilter
	for i := range filters {
		if filters[i].Name == pipeOpLimit {
			limitFilter = &filters[i]
			break
		}
	}
	require.NotNil(t, limitFilter)
	assert.Equal(t, pipeOpLimit, limitFilter.Name)
	assert.Equal(t, []string{limitKeyPeer}, limitFilter.Keys)

	eastResp, err := handleShowVPNIPsec(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyPeer, "east"}},
	}))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, eastResp.Status)

	northResp, err := handleShowVPNIPsec(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyPeer, "north"}},
	}))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, northResp.Status)
	assert.Contains(t, northResp.Error, "peer not found")
}

// TestCompletePeersWithSANoEngine proves `show vpn ipsec | limit peer` refuses
// cleanly when the IKE engine holds no SA table.
//
// VALIDATES: a stopped engine returns an actionable error rather than panicking.
// PREVENTS: a nil table dereference on `show vpn ipsec | limit peer`.
func TestCompletePeersWithSANoEngine(t *testing.T) {
	engine.SetActiveTableForTest(nil)
	resp, err := handleShowVPNIPsec(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyPeer, "east"}},
	}))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "ipsec engine not running")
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
