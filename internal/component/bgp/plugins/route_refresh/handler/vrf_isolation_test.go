// Design: docs/architecture/api/commands.md -- per-VRF route refresh command isolation
// Related: refresh.go -- handleRefresh, handleBoRR, handleEoRR
// Related: clear_soft.go -- handleBgpPeerClearSoft

package handler

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/selector"
)

type instanceRefreshCall struct {
	kind     string
	instance string
	peer     string
}

type instanceMockReactor struct {
	*mockReactor
	calls []instanceRefreshCall
}

func (m *instanceMockReactor) SendRefreshInInstance(networkInstance string, sel *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	m.calls = append(m.calls, instanceRefreshCall{kind: "refresh", instance: networkInstance, peer: sel.String()})
	return nil
}

func (m *instanceMockReactor) SendBoRRInInstance(networkInstance string, sel *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	m.calls = append(m.calls, instanceRefreshCall{kind: "borr", instance: networkInstance, peer: sel.String()})
	return nil
}

func (m *instanceMockReactor) SendEoRRInInstance(networkInstance string, sel *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	m.calls = append(m.calls, instanceRefreshCall{kind: "eorr", instance: networkInstance, peer: sel.String()})
	return nil
}

func (m *instanceMockReactor) SoftClearPeerInInstance(networkInstance string, sel *selector.Selector, _ plugin.Sender) ([]string, error) {
	m.calls = append(m.calls, instanceRefreshCall{kind: "clear-soft", instance: networkInstance, peer: sel.String()})
	return []string{"ipv4/unicast"}, nil
}

// TestRouteRefreshCommandsIsolateVRFs verifies that refresh, borr, eorr, and
// clear soft are registered as instance-scoped commands and dispatch
// overlapping peer IP 192.0.2.2 strictly to each VRF without cross-VRF bleed.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-34 (route_refresh per-VRF CLI).
// PREVENTS: VRF refresh commands hitting the default reactor table.
func TestRouteRefreshCommandsIsolateVRFs(t *testing.T) {
	for _, cmd := range []string{
		"request peer refresh",
		"request peer borr",
		"request peer eorr",
		"request peer clear soft",
	} {
		assert.True(t, command.AnswersInInstance(cmd), "%s must accept network instance", cmd)
	}

	base := &mockReactor{}
	r := &instanceMockReactor{mockReactor: base}

	makeCtx := func(inst string) *plugindispatch.CommandContext {
		ctx := newTestContext(r)
		ctx.Peer = "192.0.2.2"
		ctx.Instance = inst
		ctx.NetworkInstance = inst
		return ctx
	}

	args := familyArgs(t, "ipv4/unicast")

	// Default instance ("" and "default") calls the default reactor methods, not InInstance.
	resp, err := handleRefresh(makeCtx(""), args)
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.True(t, base.sendRefreshCalled)
	assert.Empty(t, r.calls)

	resp, err = handleRefresh(makeCtx("default"), args)
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.Empty(t, r.calls)

	// Named instances red and blue dispatch via InInstance with exact VRF names.
	for _, inst := range []string{"red", "blue"} {
		resp, err = handleRefresh(makeCtx(inst), args)
		require.NoError(t, err)
		assert.Equal(t, plugin.StatusDone, resp.Status)

		resp, err = handleBoRR(makeCtx(inst), args)
		require.NoError(t, err)
		assert.Equal(t, plugin.StatusDone, resp.Status)

		resp, err = handleEoRR(makeCtx(inst), args)
		require.NoError(t, err)
		assert.Equal(t, plugin.StatusDone, resp.Status)

		resp, err = handleBgpPeerClearSoft(makeCtx(inst), commandtest.Args())
		require.NoError(t, err)
		assert.Equal(t, plugin.StatusDone, resp.Status)
	}

	assert.False(t, base.sendBoRRCalled)
	assert.False(t, base.sendEoRRCalled)
	assert.Empty(t, base.softClearCalls)
	require.Len(t, r.calls, 8)
	assert.Equal(t, instanceRefreshCall{kind: "refresh", instance: "red", peer: "192.0.2.2"}, r.calls[0])
	assert.Equal(t, instanceRefreshCall{kind: "borr", instance: "red", peer: "192.0.2.2"}, r.calls[1])
	assert.Equal(t, instanceRefreshCall{kind: "eorr", instance: "red", peer: "192.0.2.2"}, r.calls[2])
	assert.Equal(t, instanceRefreshCall{kind: "clear-soft", instance: "red", peer: "192.0.2.2"}, r.calls[3])
	assert.Equal(t, instanceRefreshCall{kind: "refresh", instance: "blue", peer: "192.0.2.2"}, r.calls[4])
	assert.Equal(t, instanceRefreshCall{kind: "borr", instance: "blue", peer: "192.0.2.2"}, r.calls[5])
	assert.Equal(t, instanceRefreshCall{kind: "eorr", instance: "blue", peer: "192.0.2.2"}, r.calls[6])
	assert.Equal(t, instanceRefreshCall{kind: "clear-soft", instance: "blue", peer: "192.0.2.2"}, r.calls[7])
}
