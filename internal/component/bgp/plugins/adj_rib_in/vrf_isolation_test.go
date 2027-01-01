// Design: docs/architecture/plugin/rib-storage-design.md -- per-VRF Adj-RIB-In isolation
// Related: host.go -- adjRIBHost
// Related: metrics.go -- network_instance label on Adj-RIB-In metrics

package adj_rib_in

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestAdjRIBInIsolatesVRFs verifies that adjRIBHost isolates overlapping peer
// IP 192.0.2.2 in default, red, and blue across route storage, CLI queries,
// pending RPKI batch validation, and peer-down cleanup with zero cross-VRF bleed.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-34 (adj_rib_in per-VRF isolation).
// PREVENTS: routes, validation decisions, or peer-downs bleeding across VRFs.
func TestAdjRIBInIsolatesVRFs(t *testing.T) {
	t.Parallel()

	host := newAdjRIBHost(nil)
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextWithAddPath(false, nil))
	require.NoError(t, err)

	// Command declarations must opt into network instance dispatch.
	for _, decl := range commandDecls() {
		assert.True(t, decl.Instance, "command %q must declare Instance: true", decl.Name)
	}

	const peer = "192.0.2.2"
	const owner uint64 = 42
	const conn uint64 = 1

	// Bring peer up in default, red, and blue with the SAME IP, owner, and conn ID.
	for _, inst := range []string{"", "red", "blue"} {
		require.NoError(t, host.handleStructuredEvents([]any{&rpc.StructuredEvent{
			NetworkInstance: inst,
			EventType:       rpc.EventKindState,
			PeerAddress:     peer,
			PeerOwner:       owner,
			ConnectionID:    conn,
			State:           rpc.SessionStateUp,
		}}))
	}

	// Enable validation ONLY in red.
	status, _, err := host.forInstance("red").handleCommand("request bgp adj-rib-in enable-validation", nil, "*")
	require.NoError(t, err)
	require.Equal(t, statusDone, status)

	// Announce distinct prefixes from the same peer IP 192.0.2.2 in each VRF.
	feed := func(inst string, msgID uint64, nlri []byte) {
		ev := structuredFilteredEvent(t, ctxID, peer, owner, conn, msgID, rpc.EventKindUpdate, "", ipv4FilteredBody(nlri, nil))
		ev.NetworkInstance = inst
		require.NoError(t, host.handleStructuredEvents([]any{ev}))
	}
	feed("", 1, []byte{24, 10, 0, 1})     // 10.0.1.0/24 in default (installed immediately)
	feed("red", 2, []byte{24, 10, 0, 2})  // 10.0.2.0/24 in red (pending validation)
	feed("blue", 3, []byte{24, 10, 0, 3}) // 10.0.3.0/24 in blue (installed immediately)

	// Default and blue have 1 installed route each; red has 1 pending route and 0 installed.
	host.forInstance("").mu.RLock()
	assert.Equal(t, 1, installedCount(host.forInstance("")))
	assert.Empty(t, host.forInstance("").pending)
	host.forInstance("").mu.RUnlock()

	host.forInstance("red").mu.RLock()
	assert.Zero(t, installedCount(host.forInstance("red")))
	assert.Len(t, host.forInstance("red").pending, 1)
	host.forInstance("red").mu.RUnlock()

	host.forInstance("blue").mu.RLock()
	assert.Equal(t, 1, installedCount(host.forInstance("blue")))
	assert.Empty(t, host.forInstance("blue").pending)
	host.forInstance("blue").mu.RUnlock()

	// Typed batch validation for red promotes red's pending route without touching default/blue.
	res, err := host.handleBatchValidateTyped([]rpc.ValidationDecision{{
		NetworkInstance: "red",
		PeerAddr:        peer,
		PeerOwner:       owner,
		ConnectionID:    conn,
		Family:          "ipv4/unicast",
		Prefix:          "10.0.2.0/24",
		Accept:          true,
		ValState:        ValidationValid,
		MsgID:           2,
	}})
	require.NoError(t, err)
	assert.Equal(t, 1, res.Accepted)

	// Status command per instance returns only that VRF's routes.
	for _, tc := range []struct {
		inst string
		want int
	}{
		{"", 1},
		{"red", 1},
		{"blue", 1},
	} {
		st, data, cmdErr := host.forInstance(tc.inst).handleCommand(cmdAdjRIBInQueryStatus, nil, "*")
		require.NoError(t, cmdErr)
		require.Equal(t, statusDone, st)
		doc, ok := data.(map[string]any)
		require.True(t, ok)
		assert.Equal(t, tc.want, doc["total-routes"])
	}

	// Taking peer down in red clears ONLY red; default and blue keep their routes.
	require.NoError(t, host.handleStructuredEvents([]any{&rpc.StructuredEvent{
		NetworkInstance: "red",
		EventType:       rpc.EventKindState,
		PeerAddress:     peer,
		PeerOwner:       owner,
		ConnectionID:    conn,
		State:           rpc.SessionStateDown,
	}}))
	assert.Equal(t, 0, host.forInstance("red").statusDocTotalRoutes(t))
	assert.Equal(t, 1, host.forInstance("").statusDocTotalRoutes(t))
	assert.Equal(t, 1, host.forInstance("blue").statusDocTotalRoutes(t))

	// Pre-policy config parses default + named instance sections independently,
	// and tearing down only red via `{}` preserves default and blue.
	preCfg, ok, err := parseAdjRIBInConfigSections(adjRIBInConfig{}, []sdk.ConfigSection{
		{
			Root: prePolicyConfigRoot,
			Data: `{"bgp":{"pre-policy-rib":{"peer":{"192.0.2.2":{"family":["ipv4/unicast"]}}}}}`,
		},
		{
			Root:            instancePrePolicyConfigRoot,
			NetworkInstance: "red",
			Data:            `{"network":{"instance":{"red":{"bgp":{"pre-policy-rib":{"peer":{"192.0.2.2":{"family":["ipv6/unicast"]}}}}}}}}`,
		},
		{
			Root:            instancePrePolicyConfigRoot,
			NetworkInstance: "blue",
			Data:            `{"network":{"instance":{"blue":{"bgp":{"pre-policy-rib":{"peer":{"192.0.2.2":{"family":["ipv4/unicast"]}}}}}}}}`,
		},
	})
	require.NoError(t, err)
	require.True(t, ok)
	assert.Contains(t, preCfg.prePolicy.peers, "192.0.2.2")
	assert.Contains(t, preCfg.instances, "red")
	assert.Contains(t, preCfg.instances, "blue")

	preAfter, ok, err := parseAdjRIBInConfigSections(preCfg, []sdk.ConfigSection{
		{Root: instancePrePolicyConfigRoot, NetworkInstance: "red", Data: `{}`},
	})
	require.NoError(t, err)
	require.True(t, ok)
	assert.Contains(t, preAfter.prePolicy.peers, "192.0.2.2")
	assert.NotContains(t, preAfter.instances, "red")
	assert.Contains(t, preAfter.instances, "blue")
}

func (r *AdjRIBInManager) statusDocTotalRoutes(t *testing.T) int {
	t.Helper()
	st, data, err := r.handleCommand(cmdAdjRIBInQueryStatus, nil, "*")
	require.NoError(t, err)
	require.Equal(t, statusDone, st)
	doc, ok := data.(map[string]any)
	require.True(t, ok)
	total, _ := doc["total-routes"].(int)
	return total
}
