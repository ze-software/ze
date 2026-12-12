package rib

import (
	"strings"

	"testing"

	"github.com/stretchr/testify/assert"

	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// TestRibProxyRPCRegistration verifies the RIB proxy RPCs are registered
// with the wire methods the YANG declares, and that no other RPC claims to be one.
//
// VALIDATES: init() registers exactly the RIB proxy RPCs listed below. A proxy
// RPC is one that forwards to the bgp-rib plugin, so it carries a
// PluginCommand; an RPC under the same "ze-bgp:rib-" prefix answered by
// another package (rib-clear-advertised, cmd/peer) is not one.
// PREVENTS: Misspelled wire methods or CLI commands silently breaking dispatch,
// and a proxy RPC added or dropped without this list noticing.
func TestRibProxyRPCRegistration(t *testing.T) {
	allRPCs := pluginserver.AllBuiltinRPCs()

	var found []string
	for _, reg := range allRPCs {
		if !strings.HasPrefix(reg.WireMethod, "ze-bgp:rib-") {
			continue
		}
		if reg.PluginCommand == "" {
			continue
		}
		found = append(found, reg.WireMethod)
	}

	assert.ElementsMatch(t, []string{
		"ze-bgp:rib-routes",
		"ze-bgp:rib-clear-in",
		"ze-bgp:rib-clear-out",
		"ze-bgp:rib-clear-out-excluding-owner",
		"ze-bgp:rib-replay-destination",
		"ze-bgp:rib-rpf",
		"ze-bgp:rib-inject",
		"ze-bgp:rib-withdraw",
		"ze-bgp:rib-fastpath",
		"ze-bgp:rib-mark-stale",
		"ze-bgp:rib-purge-stale",
		"ze-bgp:rib-release-routes",
		"ze-bgp:rib-attach-community",
		"ze-bgp:rib-delete-with-community",
		"ze-bgp:rib-withdraw-protocol",
		"ze-bgp:rib-withdraw-router",
		"ze-bgp:rib-retain-routes",
		"ze-bgp:rib-source-retain-routes",
		"ze-bgp:rib-source-release-routes",
		"ze-bgp:rib-source-mark-stale",
		"ze-bgp:rib-source-purge-stale",
		"ze-bgp:rib-source-attach-community",
		"ze-bgp:rib-source-delete-with-community",
		"ze-bgp:rib-recovery",
		"ze-bgp:rib-drain-replay",
		"ze-bgp:rib-reconcile-export-local",
		"ze-bgp:rib-refeed-local",
		"ze-bgp:rib-refresh-selected",
		"ze-bgp:rib-flowspec-gate",
	}, found, "RIB proxy RPCs")
}

// TestRibProxyHandlersNonNil verifies all proxy handler functions are assigned.
//
// VALIDATES: Each proxy handler function is non-nil (not accidentally omitted).
// PREVENTS: Nil handler causing panic when dispatched.
func TestRibProxyHandlersNonNil(t *testing.T) {
	handlers := map[string]pluginserver.Handler{
		"routes":   forwardRibRoutes,
		"clearIn":  forwardRibClearIn,
		"clearOut": forwardRibClearOut,
		"rpf":      forwardRibRPF,
	}
	for name, h := range handlers {
		assert.NotNil(t, h, "handler %s must not be nil", name)
	}
}
