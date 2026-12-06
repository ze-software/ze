// Design: docs/architecture/config/apply-ordering.md — BGP peer operation handlers
// Related: operation.go — peerSettingsFromOperationConfig

package reactor

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/configop"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestPeerSettingsFromOperationConfigSetsName verifies that
// peerSettingsFromOperationConfig sets settings.Name = peerName matching
// PeersFromTree, so a peer added without a reloadFunc can be found and removed
// by name on a subsequent operation.
//
// VALIDATES: AC-18 — peerSettingsFromOperationConfig populates settings.Name.
// PREVENTS: add-peer without a reloadFunc producing a nameless running peer
// whose later remove-peer fails with "is not running".
func TestPeerSettingsFromOperationConfigSetsName(t *testing.T) {
	r := New(&Config{})
	adapter := &reactorAPIAdapter{r: r}
	peerJSON := json.RawMessage(`{"connection":{"remote":{"ip":"203.0.113.1"},"local":{"ip":"192.0.2.1"}},"session":{"asn":{"local":"65000","remote":"65001"}}}`)

	addOp := rpc.ConfigOperation{
		ID:    "bgp-add-peer-edge",
		Root:  "bgp",
		Owner: "bgp",
		Type:  configop.AddPeer,
		Target: rpc.ResourceRef{
			Kind: rpc.ResourcePeer,
			Peer: "edge",
		},
		Params: rpc.ConfigOperationParams{
			Peer:    "edge",
			Address: "192.0.2.1",
			Config:  peerJSON,
		},
	}

	// Direct check on peerSettingsFromOperationConfig (with and without reactor).
	settings, err := adapter.peerSettingsFromOperationConfig(&addOp)
	require.NoError(t, err)
	assert.Equal(t, "edge", settings.Name)

	nilReactorSettings, err := (&reactorAPIAdapter{}).peerSettingsFromOperationConfig(&addOp)
	require.NoError(t, err)
	assert.Equal(t, "edge", nilReactorSettings.Name)

	// End-to-end: add-peer via operation fallback, then remove-peer by name.
	jAdd := &testJournal{}
	_, err = adapter.applyConfigOperation(&addOp, jAdd)
	require.NoError(t, err)
	require.Len(t, r.Peers(), 1)
	assert.Equal(t, "edge", r.Peers()[0].Settings().Name)

	removeOp := rpc.ConfigOperation{
		ID:    "bgp-remove-peer-edge",
		Root:  "bgp",
		Owner: "bgp",
		Type:  configop.RemovePeer,
		Target: rpc.ResourceRef{
			Kind: rpc.ResourcePeer,
			Peer: "edge",
		},
		Params: rpc.ConfigOperationParams{
			Peer:      "edge",
			Address:   "192.0.2.1",
			OldConfig: peerJSON,
		},
	}
	jRemove := &testJournal{}
	out, err := adapter.applyConfigOperation(&removeOp, jRemove)
	require.NoError(t, err)
	require.NotNil(t, out)
	assert.Equal(t, rpc.StatusOK, out.Status)
	assert.Empty(t, r.Peers())
}
