package rr

import (
	"strings"

	"testing"

	"github.com/stretchr/testify/assert"

	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func TestShowRRRPCRegistration(t *testing.T) {
	allRPCs := plugindispatch.AllBuiltinRPCs()

	var found []string
	for _, reg := range allRPCs {
		if reg.WireMethod == "ze-bgp:show-rr" || strings.HasPrefix(reg.WireMethod, "ze-bgp:show-rr-") {
			found = append(found, reg.WireMethod)
		}
	}

	assert.Len(t, found, 2, "expected 2 RR proxy RPCs")

	byWire := make(map[string]bool, len(found))
	for _, w := range found {
		byWire[w] = true
	}

	for _, wire := range []string{
		"ze-bgp:show-rr",
		"ze-bgp:show-rr-peers",
	} {
		assert.True(t, byWire[wire], "missing RPC: %s", wire)
	}
	assert.False(t, byWire["ze-bgp:show-rr-status"], "retired RPC ze-bgp:show-rr-status must be deleted")
}

func TestShowRRPluginCommands(t *testing.T) {
	allRPCs := plugindispatch.AllBuiltinRPCs()

	expected := map[string]string{
		"ze-bgp:show-rr":       "show rr",
		"ze-bgp:show-rr-peers": "show rr peers",
	}

	matched := 0
	for _, reg := range allRPCs {
		if cmd, ok := expected[reg.WireMethod]; ok {
			assert.Equal(t, cmd, reg.PluginCommand, "wrong PluginCommand for %s", reg.WireMethod)
			matched++
		}
	}
	assert.Equal(t, len(expected), matched, "all expected RR plugin commands must be registered")
}

func TestShowRRHandlersNonNil(t *testing.T) {
	handlers := map[string]any{
		"root":  forwardShowRR,
		"peers": forwardShowRRPeers,
	}
	for name, h := range handlers {
		assert.NotNil(t, h, "handler %s must not be nil", name)
	}
}
